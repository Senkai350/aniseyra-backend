package httpapi

import (
 "context"
 "database/sql"
 "errors"
 "strings"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/keygate"
 "github.com/danielgtaylor/huma/v2"
)
type LicenseListInput struct{ AuthInput; Page; UserID int64 `query:"userId" required:"false" minimum:"0"` }
type BindLicenseInput struct{ IDInput; Body struct{ Key string `json:"key" minLength:"8" maxLength:"256" writeOnly:"true"` } }
type LicenseActionInput struct{ IDInput; Body struct{ Action string `json:"action" enum:"disable,enable,suspend,reinstate,revoke"` } }
const licenseSQL=`SELECT l.id,l.user_id,u.login,l.external_id,l.plan_id,l.enabled,l.created_at,l.updated_at FROM licenses l JOIN users u ON u.id=l.user_id`
func scanLicense(r rowScanner)(domain.License,error){
 var l domain.License;err:=r.Scan(&l.ID,&l.UserID,&l.Login,&l.ExternalID,&l.PlanID,&l.Enabled,&l.CreatedAt,&l.UpdatedAt);return l,err
}
func(s *Server) licenses(ctx context.Context,userID int64,limit,offset int)([]domain.License,error){
 rows,err:=s.DB.QueryContext(ctx,licenseSQL+" WHERE ($1=0 OR l.user_id=$1) ORDER BY l.id DESC LIMIT $2 OFFSET $3",userID,limit,offset);if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.License{};for rows.Next(){l,e:=scanLicense(rows);if e!=nil{return nil,e};list=append(list,l)};return list,rows.Err()
}
func(s *Server) checkLicense(ctx context.Context,id,userID int64)(keygate.Claims,error){
 var enc []byte;var subject,external string
 err:=s.DB.QueryRowContext(ctx,"SELECT l.encrypted_key,u.license_subject,l.external_id FROM licenses l JOIN users u ON u.id=l.user_id WHERE l.id=$1 AND l.user_id=$2 AND l.enabled AND u.deleted_at IS NULL",id,userID).Scan(&enc,&subject,&external)
 if errors.Is(err,sql.ErrNoRows){return keygate.Claims{},keygate.ErrDenied};if err!=nil{return keygate.Claims{},err}
 subject="aniseyra:"+subject;key,err:=s.Keygate.Decrypt(enc,subject);if err!=nil{return keygate.Claims{},err}
 claims,err:=s.Keygate.Verify(ctx,"verify",key,subject);if err!=nil{return claims,err}
 if claims.LicenseID!=external{return keygate.Claims{},keygate.ErrDenied}
 return claims,nil
}
// The authenticated account, never a client-supplied license key or user ID,
// determines the licenses that can authorize a protected resource.
func(s *Server) licenseAccess(ctx context.Context,userID int64)(*time.Time,error){
 rows,err:=s.DB.QueryContext(ctx,"SELECT id FROM licenses WHERE user_id=$1 AND enabled ORDER BY id",userID);if err!=nil{return nil,err}
 ids:=[]int64{};for rows.Next(){var id int64;if err=rows.Scan(&id);err!=nil{rows.Close();return nil,err};ids=append(ids,id)};err=rows.Err();rows.Close();if err!=nil{return nil,err}
 var last int64;var valid bool;var unavailable bool
 for _,id:=range ids{
  claims,e:=s.checkLicense(ctx,id,userID)
  if e!=nil{if errors.Is(e,keygate.ErrDenied){continue};if errors.Is(e,keygate.ErrUnavailable){unavailable=true;continue};return nil,e}
  valid=true;if claims.UpdatesUntil==0{return nil,nil};if claims.UpdatesUntil>last{last=claims.UpdatesUntil}
 }
 if valid{v:=time.Unix(last,0).UTC();return &v,nil}
 if unavailable{return nil,keygate.ErrUnavailable};return nil,keygate.ErrDenied
}
func(s *Server) registerLicenses(api huma.API){
 huma.Register(api,op("GET","/licenses","list-licenses","Licenses",true),func(ctx context.Context,in *LicenseListInput)(*Response[[]domain.License],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err};list,err:=s.licenses(ctx,in.UserID,in.Limit,in.Offset);if err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("GET","/licenses/me","my-licenses","Licenses",true),func(ctx context.Context,in *AuthInput)(*Response[[]domain.LicenseStatus],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err};list,err:=s.licenses(ctx,p.User.ID,200,0);if err!=nil{return nil,fail(err)}
  result:=[]domain.LicenseStatus{};for _,l:=range list{status:=domain.LicenseStatus{License:l};if l.Enabled{claims,e:=s.checkLicense(ctx,l.ID,p.User.ID);if e!=nil&&!errors.Is(e,keygate.ErrDenied){return nil,fail(e)};if e==nil{status.Valid=true;status.UpdatesUntil=claims.UpdatesUntil}};result=append(result,status)};return good(result)
 })
 huma.Register(api,op("POST","/users/{id}/licenses","bind-license-to-user","Licenses",true),func(ctx context.Context,in *BindLicenseInput)(*Response[domain.License],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  key:=strings.TrimSpace(in.Body.Key);if len(key)<8||len(key)>256{return nil,huma.Error400BadRequest("Invalid license key")}
  tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  // Serialize assignments so a key cannot be activated concurrently for two accounts.
  if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291113)");err!=nil{return nil,fail(err)}
  var subject string;if err=tx.QueryRowContext(ctx,"SELECT license_subject FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE",in.ID).Scan(&subject);err!=nil{return nil,fail(err)}
  var exists bool;if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM licenses WHERE key_hash=$1)",auth.TokenHash(key)).Scan(&exists);err!=nil{return nil,fail(err)};if exists{return nil,huma.Error409Conflict("License has already been assigned")}
  var count int;if err=tx.QueryRowContext(ctx,"SELECT count(*) FROM licenses WHERE user_id=$1 AND enabled",in.ID).Scan(&count);err!=nil{return nil,fail(err)};if count>=10{return nil,huma.Error409Conflict("Too many active licenses")}
  subject="aniseyra:"+subject
  enc,err:=s.Keygate.Encrypt(key,subject);if err!=nil{return nil,fail(err)}
  claims,err:=s.Keygate.Verify(ctx,"activate",key,subject);if err!=nil{return nil,fail(err)}
  var id int64;err=tx.QueryRowContext(ctx,"INSERT INTO licenses(user_id,external_id,plan_id,key_hash,encrypted_key) VALUES($1,$2,$3,$4,$5) RETURNING id",in.ID,claims.LicenseID,claims.PlanID,auth.TokenHash(key),enc).Scan(&id);if err!=nil{return nil,fail(err)}
  l,err:=scanLicense(tx.QueryRowContext(ctx,licenseSQL+" WHERE l.id=$1",id));if err!=nil{return nil,fail(err)}
  if err=tx.Commit();err!=nil{return nil,fail(err)};return good(l)
 })
 huma.Register(api,op("POST","/licenses/{id}/action","change-license-status","Licenses",true),func(ctx context.Context,in *LicenseActionInput)(*Response[domain.License],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291113)");err!=nil{return nil,fail(err)}
  var userID int64;var external,subject string;var enc []byte
  if err=tx.QueryRowContext(ctx,"SELECT l.user_id,l.external_id,u.license_subject,l.encrypted_key FROM licenses l JOIN users u ON u.id=l.user_id WHERE l.id=$1 AND u.deleted_at IS NULL FOR UPDATE OF u,l",in.ID).Scan(&userID,&external,&subject,&enc);err!=nil{return nil,fail(err)}
  action:=in.Body.Action;enabled:=action=="enable"||action=="reinstate"
  if action=="suspend"||action=="reinstate"||action=="revoke"{if err=s.Keygate.Action(ctx,external,action);err!=nil{return nil,fail(err)}}
  if enabled{
   var count int;if err=tx.QueryRowContext(ctx,"SELECT count(*) FROM licenses WHERE user_id=$1 AND enabled AND id<>$2",userID,in.ID).Scan(&count);err!=nil{return nil,fail(err)};if count>=10{return nil,huma.Error409Conflict("Too many active licenses")}
   subject="aniseyra:"+subject;key,e:=s.Keygate.Decrypt(enc,subject);if e!=nil{return nil,fail(e)};claims,e:=s.Keygate.Verify(ctx,"verify",key,subject);if e!=nil{return nil,fail(e)};if claims.LicenseID!=external{return nil,fail(keygate.ErrDenied)}
  }
  if _,err=tx.ExecContext(ctx,"UPDATE licenses SET enabled=$1 WHERE id=$2",enabled,in.ID);err!=nil{return nil,fail(err)}
  l,err:=scanLicense(tx.QueryRowContext(ctx,licenseSQL+" WHERE l.id=$1",in.ID));if err!=nil{return nil,fail(err)}
  if err=tx.Commit();err!=nil{return nil,fail(err)};return good(l)
 })
}
