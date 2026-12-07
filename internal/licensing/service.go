package licensing

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "regexp"
 "strings"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
)

type Service struct{ DB *sql.DB; Signer *Signer }
type scanner interface{Scan(...any)error}
type queryer interface{QueryRowContext(context.Context,string,...any)*sql.Row}
const planSQL=`SELECT id,name,description,duration_days,updates_days,max_devices,to_json(features),enabled,created_at,updated_at FROM license_plans`
const licenseSQL=`SELECT l.id,l.user_id,u.login,l.plan_id,p.name,
 CASE WHEN l.status='active' AND l.expires_at<=now() THEN 'expired' ELSE l.status END,
 l.expires_at,l.updates_until,l.max_devices,to_json(l.features),
 (SELECT count(*) FROM license_activations a WHERE a.license_id=l.id AND a.revoked_at IS NULL),
 l.created_at,l.updated_at
 FROM licenses l JOIN users u ON u.id=l.user_id JOIN license_plans p ON p.id=l.plan_id`
const activationSQL=`SELECT id,license_id,label,platform,encode(public_key,'hex'),revoked_at,last_seen_at,created_at,updated_at FROM license_activations`
var featureCode=regexp.MustCompile("^[a-z][a-z0-9_.-]{0,63}$")

func scanPlan(r scanner)(domain.LicensePlan,error){
 var p domain.LicensePlan;var features []byte
 err:=r.Scan(&p.ID,&p.Name,&p.Description,&p.DurationDays,&p.UpdatesDays,&p.MaxDevices,&features,&p.Enabled,&p.CreatedAt,&p.UpdatedAt)
 if err==nil{err=json.Unmarshal(features,&p.Features)};return p,err
}
func scanLicense(r scanner)(domain.License,error){
 var l domain.License;var features []byte
 err:=r.Scan(&l.ID,&l.UserID,&l.Login,&l.PlanID,&l.PlanName,&l.Status,&l.ExpiresAt,&l.UpdatesUntil,&l.MaxDevices,&features,&l.ActiveDevices,&l.CreatedAt,&l.UpdatedAt)
 if err==nil{err=json.Unmarshal(features,&l.Features)};return l,err
}
func scanActivation(r scanner)(domain.Activation,error){
 var a domain.Activation;err:=r.Scan(&a.ID,&a.LicenseID,&a.Label,&a.Platform,&a.PublicKey,&a.RevokedAt,&a.LastSeenAt,&a.CreatedAt,&a.UpdatedAt);return a,err
}
func getLicense(ctx context.Context,q queryer,id int64)(domain.License,error){
 return scanLicense(q.QueryRowContext(ctx,licenseSQL+" WHERE l.id=$1",id))
}
func event(ctx context.Context,tx *sql.Tx,id,actor int64,action,detail string)error{
 _,err:=tx.ExecContext(ctx,"INSERT INTO license_events(license_id,actor_id,action,detail) VALUES($1,$2,$3,$4)",id,actor,action,detail);return err
}
func(s Service) Plans(ctx context.Context)([]domain.LicensePlan,error){
 rows,err:=s.DB.QueryContext(ctx,planSQL+" ORDER BY id");if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.LicensePlan{};for rows.Next(){p,e:=scanPlan(rows);if e!=nil{return nil,e};list=append(list,p)};return list,rows.Err()
}
func(s Service) SavePlan(ctx context.Context,id int64,in domain.PlanInput)(domain.LicensePlan,error){
 in.Name=strings.TrimSpace(in.Name);if in.Name==""||len(in.Name)>64||in.Name=="Legacy"||len(in.Features)>32{return domain.LicensePlan{},ErrInvalid}
 seen:=map[string]bool{};for _,f:=range in.Features{if !featureCode.MatchString(f)||seen[f]{return domain.LicensePlan{},ErrInvalid};seen[f]=true}
 if in.Features==nil{in.Features=[]string{}}
 raw,err:=json.Marshal(in.Features);if err!=nil{return domain.LicensePlan{},err}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return domain.LicensePlan{},err};defer tx.Rollback()
 args:=[]any{in.Name,in.Description,in.DurationDays,in.UpdatesDays,in.MaxDevices,string(raw),in.Enabled}
 if id==0{err=tx.QueryRowContext(ctx,`INSERT INTO license_plans(name,description,duration_days,updates_days,max_devices,features,enabled)
 VALUES($1,$2,$3,$4,$5,ARRAY(SELECT jsonb_array_elements_text($6::jsonb)),$7) RETURNING id`,args...).Scan(&id)
 }else{
 args=append(args,id)
 err=tx.QueryRowContext(ctx,`UPDATE license_plans SET name=$1,description=$2,duration_days=$3,updates_days=$4,max_devices=$5,
 features=ARRAY(SELECT jsonb_array_elements_text($6::jsonb)),enabled=$7 WHERE id=$8 AND name<>'Legacy' RETURNING id`,args...).Scan(&id)
 }
 if err!=nil{return domain.LicensePlan{},err}
 p,err:=scanPlan(tx.QueryRowContext(ctx,planSQL+" WHERE id=$1",id));if err!=nil{return p,err}
 return p,tx.Commit()
}
func(s Service) List(ctx context.Context,userID int64,limit,offset int)([]domain.License,error){
 rows,err:=s.DB.QueryContext(ctx,licenseSQL+" WHERE ($1=0 OR l.user_id=$1) ORDER BY l.id DESC LIMIT $2 OFFSET $3",userID,limit,offset);if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.License{};for rows.Next(){l,e:=scanLicense(rows);if e!=nil{return nil,e};list=append(list,l)};return list,rows.Err()
}
func(s Service) Issue(ctx context.Context,userID,planID,actor int64)(domain.License,error){
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return domain.License{},err};defer tx.Rollback()
 var uid int64
 if err=tx.QueryRowContext(ctx,"SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE",userID).Scan(&uid);err!=nil{return domain.License{},err}
 var id int64
 err=tx.QueryRowContext(ctx,`INSERT INTO licenses(user_id,plan_id,status,expires_at,updates_until,max_devices,features)
 SELECT $1,id,'active',now()+duration_days*interval '1 day',now()+updates_days*interval '1 day',max_devices,features
 FROM license_plans WHERE id=$2 AND enabled RETURNING id`,uid,planID).Scan(&id)
 if err!=nil{return domain.License{},err}
 if err=event(ctx,tx,id,actor,"issued","Plan terms copied at issuance");err!=nil{return domain.License{},err}
 l,err:=getLicense(ctx,tx,id);if err!=nil{return l,err};return l,tx.Commit()
}
func lockLicense(ctx context.Context,tx *sql.Tx,id int64)(domain.License,error){
 var locked int64
 err:=tx.QueryRowContext(ctx,"SELECT id FROM licenses WHERE id=$1 FOR UPDATE",id).Scan(&locked);if err!=nil{return domain.License{},err}
 return getLicense(ctx,tx,id)
}
func(s Service) ChangeStatus(ctx context.Context,id,actor int64,action string)(domain.License,error){
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return domain.License{},err};defer tx.Rollback()
 l,err:=lockLicense(ctx,tx,id);if err!=nil{return l,err}
 if l.Status=="revoked"{return l,ErrConflict}
 var status string
 switch action{case "suspend":status="suspended";case "reinstate":status="active";case "revoke":status="revoked";default:return l,ErrInvalid}
 if status=="active"{
  var deleted bool;if err=tx.QueryRowContext(ctx,"SELECT deleted_at IS NOT NULL FROM users WHERE id=$1",l.UserID).Scan(&deleted);err!=nil{return l,err}
  if deleted||(l.ExpiresAt!=nil&&!l.ExpiresAt.After(time.Now())){return l,ErrConflict}
 }
 if _,err=tx.ExecContext(ctx,"UPDATE licenses SET status=$1 WHERE id=$2",status,id);err!=nil{return l,err}
 if status!="active"{
  if _,err=tx.ExecContext(ctx,"UPDATE license_activations SET token_hash=NULL,token_expires_at=NULL,revoked_at=CASE WHEN $2='revoked' THEN COALESCE(revoked_at,now()) ELSE revoked_at END WHERE license_id=$1",id,status);err!=nil{return l,err}
 }
 if err=event(ctx,tx,id,actor,action,"");err!=nil{return l,err}
 l,err=getLicense(ctx,tx,id);if err!=nil{return l,err};return l,tx.Commit()
}
func(s Service) UpdateTerms(ctx context.Context,id,actor int64,terms domain.LicenseTerms)(domain.License,error){
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return domain.License{},err};defer tx.Rollback()
 l,err:=lockLicense(ctx,tx,id);if err!=nil{return l,err};if l.Status=="revoked"{return l,ErrConflict}
 if terms.MaxDevices!=nil&&*terms.MaxDevices<l.ActiveDevices{return l,ErrConflict}
 if _,err=tx.ExecContext(ctx,"UPDATE licenses SET expires_at=$1,updates_until=$2,max_devices=$3 WHERE id=$4",terms.ExpiresAt,terms.UpdatesUntil,terms.MaxDevices,id);err!=nil{return l,err}
 // Current grants must be refreshed after a term change. Existing offline grants
 // remain valid until their short signed expiry.
 if _,err=tx.ExecContext(ctx,"UPDATE license_activations SET token_hash=NULL,token_expires_at=NULL WHERE license_id=$1",id);err!=nil{return l,err}
 if err=event(ctx,tx,id,actor,"terms_updated","");err!=nil{return l,err}
 l,err=getLicense(ctx,tx,id);if err!=nil{return l,err};return l,tx.Commit()
}
func(s Service) Challenge(ctx context.Context,userID,id int64)(domain.Challenge,error){
 token,err:=auth.RandomToken();if err!=nil{return domain.Challenge{},err}
 expires:=time.Now().UTC().Add(ChallengeTTL)
 res,err:=s.DB.ExecContext(ctx,`INSERT INTO license_challenges(challenge_hash,user_id,license_id,expires_at)
 SELECT $1,u.id,l.id,$4 FROM licenses l JOIN users u ON u.id=l.user_id
 WHERE l.id=$2 AND l.user_id=$3 AND u.deleted_at IS NULL AND l.status='active' AND (l.expires_at IS NULL OR l.expires_at>now())`,auth.TokenHash(token),id,userID,expires)
 if err!=nil{return domain.Challenge{},err};n,err:=res.RowsAffected();if err!=nil{return domain.Challenge{},err};if n!=1{return domain.Challenge{},ErrDenied}
 return domain.Challenge{Challenge:token,ExpiresAt:expires},nil
}
type DeviceProof struct{ PublicKey,Signature,Challenge,Label,Platform string }
func(s Service) Activate(ctx context.Context,userID,id int64,in DeviceProof)(domain.DeviceGrant,error){
 var out domain.DeviceGrant
 key,err:=VerifyProof(in.PublicKey,in.Signature,in.Challenge);if err!=nil{return out,err}
 if strings.TrimSpace(in.Label)==""{return out,ErrInvalid}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return out,err};defer tx.Rollback()
 l,err:=lockLicense(ctx,tx,id)
 if errors.Is(err,sql.ErrNoRows){return out,ErrDenied};if err!=nil{return out,err}
 if l.UserID!=userID||l.Status!="active"{return out,ErrDenied}
 var deleted bool
 if err=tx.QueryRowContext(ctx,"SELECT deleted_at IS NOT NULL FROM users WHERE id=$1",userID).Scan(&deleted);err!=nil{return out,err};if deleted{return out,ErrDenied}
 res,err:=tx.ExecContext(ctx,"DELETE FROM license_challenges WHERE challenge_hash=$1 AND user_id=$2 AND license_id=$3 AND expires_at>now()",auth.TokenHash(in.Challenge),userID,id)
 if err!=nil{return out,err};n,err:=res.RowsAffected();if err!=nil{return out,err};if n!=1{return out,ErrDenied}
 var activationID int64;var revoked *time.Time
 err=tx.QueryRowContext(ctx,"SELECT id,revoked_at FROM license_activations WHERE license_id=$1 AND public_key=$2",id,key).Scan(&activationID,&revoked)
 fresh:=errors.Is(err,sql.ErrNoRows)
 if !fresh&&err!=nil{return out,err};if revoked!=nil{return out,ErrDenied}
 if fresh&&l.MaxDevices!=nil&&l.ActiveDevices>=*l.MaxDevices{return out,ErrConflict}
 token,err:=auth.RandomToken();if err!=nil{return out,err}
 now:=time.Now().UTC();if l.ExpiresAt!=nil&&!l.ExpiresAt.After(now){return out,ErrDenied}
 expires:=deadline(now,DeviceTTL,l.ExpiresAt)
 if fresh{
  err=tx.QueryRowContext(ctx,`INSERT INTO license_activations(license_id,public_key,label,platform,token_hash,token_expires_at)
 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`,id,key,in.Label,in.Platform,auth.TokenHash(token),expires).Scan(&activationID)
  if err!=nil{return out,err};if err=event(ctx,tx,id,userID,"device_activated","Device registered");err!=nil{return out,err}
 }else{
  if _,err=tx.ExecContext(ctx,"UPDATE license_activations SET label=$1,platform=$2,last_seen_at=now(),token_hash=$3,token_expires_at=$4 WHERE id=$5",in.Label,in.Platform,auth.TokenHash(token),expires,activationID);err!=nil{return out,err}
 }
 activation,err:=scanActivation(tx.QueryRowContext(ctx,activationSQL+" WHERE id=$1",activationID));if err!=nil{return out,err}
 out=domain.DeviceGrant{Activation:activation,DeviceToken:token,ExpiresAt:expires}
 if s.Signer.PublicKey()!=""{
  offlineEnd:=deadline(now,OfflineTTL,l.ExpiresAt).Truncate(time.Second)
  if offlineEnd.After(now){
   claims:=domain.OfflineClaims{Version:1,Audience:"aniseyra-offline",UserID:userID,LicenseID:id,ActivationID:activationID,PublicKey:activation.PublicKey,Features:l.Features,UpdatesUntil:l.UpdatesUntil,IssuedAt:now.Unix(),ExpiresAt:offlineEnd.Unix()}
   out.OfflineToken,err=s.Signer.Sign(claims);if err!=nil{return out,err};out.OfflineExpiresAt=&offlineEnd
  }
 }
 if err=tx.Commit();err!=nil{return domain.DeviceGrant{},err};return out,nil
}
func(s Service) ReleaseAccess(ctx context.Context,userID int64,token string)(*time.Time,error){
 if len(token)!=43{return nil,ErrDenied}
 var cutoff *time.Time
 err:=s.DB.QueryRowContext(ctx,`SELECT l.updates_until FROM license_activations a JOIN licenses l ON l.id=a.license_id JOIN users u ON u.id=l.user_id
 WHERE a.token_hash=$1 AND a.token_expires_at>now() AND a.revoked_at IS NULL AND l.user_id=$2 AND u.deleted_at IS NULL
 AND l.status='active' AND (l.expires_at IS NULL OR l.expires_at>now())`,auth.TokenHash(token),userID).Scan(&cutoff)
 if errors.Is(err,sql.ErrNoRows){return nil,ErrDenied};return cutoff,err
}
func(s Service) allowedOwner(ctx context.Context,id,userID int64,manage bool)error{
 var exists bool;err:=s.DB.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM licenses WHERE id=$1 AND ($2 OR user_id=$3))",id,manage,userID).Scan(&exists)
 if err!=nil{return err};if !exists{return sql.ErrNoRows};return nil
}
func(s Service) Devices(ctx context.Context,id,userID int64,manage bool)([]domain.Activation,error){
 if err:=s.allowedOwner(ctx,id,userID,manage);err!=nil{return nil,err}
 rows,err:=s.DB.QueryContext(ctx,activationSQL+" WHERE license_id=$1 ORDER BY revoked_at NULLS FIRST,id DESC",id);if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.Activation{};for rows.Next(){a,e:=scanActivation(rows);if e!=nil{return nil,e};list=append(list,a)};return list,rows.Err()
}
func(s Service) RevokeDevice(ctx context.Context,id,deviceID,actor int64,manage bool)error{
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 l,err:=lockLicense(ctx,tx,id);if err!=nil{return err}
 if !manage&&l.UserID!=actor{return sql.ErrNoRows}
 res,err:=tx.ExecContext(ctx,"UPDATE license_activations SET revoked_at=now(),token_hash=NULL,token_expires_at=NULL WHERE id=$1 AND license_id=$2 AND revoked_at IS NULL",deviceID,id)
 if err!=nil{return err};n,err:=res.RowsAffected();if err!=nil{return err};if n==0{return sql.ErrNoRows}
 if err=event(ctx,tx,id,actor,"device_revoked","");err!=nil{return err};return tx.Commit()
}
func(s Service) Events(ctx context.Context,id int64,limit,offset int)([]domain.LicenseEvent,error){
 if err:=s.allowedOwner(ctx,id,0,true);err!=nil{return nil,err}
 rows,err:=s.DB.QueryContext(ctx,"SELECT id,license_id,actor_id,action,detail,created_at,updated_at FROM license_events WHERE license_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3",id,limit,offset);if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.LicenseEvent{};for rows.Next(){var e domain.LicenseEvent;if err=rows.Scan(&e.ID,&e.LicenseID,&e.ActorID,&e.Action,&e.Detail,&e.CreatedAt,&e.UpdatedAt);err!=nil{return nil,err};list=append(list,e)};return list,rows.Err()
}
