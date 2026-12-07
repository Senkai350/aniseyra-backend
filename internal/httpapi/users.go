package httpapi
import (
 "context"
 "database/sql"
 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/danielgtaylor/huma/v2"
)
type CredentialsInput struct{ Body domain.Credentials }
type CreateUserInput struct{ AuthInput; Body domain.Credentials }
type UsersInput struct{ AuthInput; Page }
type UserRolesInput struct{ IDInput; Body struct{ RoleIDs []int64 `json:"roleIds" minItems:"1" maxItems:"32" uniqueItems:"true"` } }
func validCredentials(c domain.Credentials)error{
 if !auth.ValidLogin(auth.NormalizeLogin(c.Login))||len(c.Password)<12||len(c.Password)>72{return huma.Error400BadRequest("Invalid login or password length (12-72 bytes)")};return nil
}
func(s *Server) registerUsers(api huma.API){
 huma.Register(api,op("GET","/users/options","search-user-options","Users",true),s.userOptions)
 huma.Register(api,op("POST","/auth/register","register","Auth",false),func(ctx context.Context,in *CredentialsInput)(*Response[domain.User],error){
  if err:=validCredentials(in.Body);err!=nil{return nil,err};u,err:=s.Auth.Create(ctx,in.Body.Login,in.Body.Password);if err!=nil{return nil,fail(err)};return good(u)
 })
 huma.Register(api,op("POST","/auth/login","login","Auth",false),func(ctx context.Context,in *CredentialsInput)(*Response[domain.LoginResult],error){
  result,err:=s.Auth.Login(ctx,in.Body.Login,in.Body.Password);if err!=nil{return nil,fail(err)};return good(result)
 })
 huma.Register(api,op("GET","/auth/me","current-user","Auth",true),func(ctx context.Context,in *AuthInput)(*Response[domain.User],error){p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err};return good(p.User)})
 huma.Register(api,op("POST","/auth/logout","logout","Auth",true),func(ctx context.Context,in *AuthInput)(*Response[domain.OK],error){if _,err:=s.principal(ctx,in.Authorization);err!=nil{return nil,err};if err:=s.Auth.Logout(ctx,in.Authorization);err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})})
 huma.Register(api,op("GET","/users","list-users","Users",true),func(ctx context.Context,in *UsersInput)(*Response[[]domain.User],error){
  if _,err:=s.require(ctx,in.Authorization,"users.read");err!=nil{return nil,err};u,err:=s.Auth.Users(ctx,in.Limit,in.Offset);if err!=nil{return nil,fail(err)};return good(u)
 })
 huma.Register(api,op("POST","/users","create-user","Users",true),func(ctx context.Context,in *CreateUserInput)(*Response[domain.User],error){
  if _,err:=s.require(ctx,in.Authorization,"users.write");err!=nil{return nil,err};if err:=validCredentials(in.Body);err!=nil{return nil,err};u,err:=s.Auth.Create(ctx,in.Body.Login,in.Body.Password);if err!=nil{return nil,fail(err)};return good(u)
 })
 huma.Register(api,op("GET","/users/{id}","get-user","Users",true),func(ctx context.Context,in *IDInput)(*Response[domain.User],error){
  if _,err:=s.require(ctx,in.Authorization,"users.read");err!=nil{return nil,err};u,err:=s.Auth.User(ctx,in.ID);if err!=nil{return nil,fail(err)};return good(u)
 })
 huma.Register(api,op("DELETE","/users/{id}","delete-user","Users",true),func(ctx context.Context,in *IDInput)(*Response[domain.OK],error){
  p,err:=s.require(ctx,in.Authorization,"users.write");if err!=nil{return nil,err};if p.User.ID==in.ID{return nil,huma.Error409Conflict("Cannot delete yourself")}
  tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291112)");err!=nil{return nil,fail(err)}
  var targetAdmin bool;if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM user_roles ur JOIN roles r ON r.id=ur.role_id WHERE ur.user_id=$1 AND r.name='admin')",in.ID).Scan(&targetAdmin);err!=nil{return nil,fail(err)}
  if targetAdmin{return nil,huma.Error409Conflict("Remove administrator role first")}
  res,err:=tx.ExecContext(ctx,"UPDATE users SET deleted_at=now(),password_hash='' WHERE id=$1 AND deleted_at IS NULL",in.ID);if err!=nil{return nil,fail(err)};n,_:=res.RowsAffected();if n==0{return nil,fail(sql.ErrNoRows)}
  if _,err=tx.ExecContext(ctx,"DELETE FROM sessions WHERE user_id=$1",in.ID);err!=nil{return nil,fail(err)}
  if _,err=tx.ExecContext(ctx,"INSERT INTO license_events(license_id,actor_id,action,detail) SELECT id,$2,'account_deleted','Owner account deleted' FROM licenses WHERE user_id=$1 AND status<>'revoked'",in.ID,p.User.ID);err!=nil{return nil,fail(err)}
  if _,err=tx.ExecContext(ctx,"UPDATE licenses SET status='revoked' WHERE user_id=$1",in.ID);err!=nil{return nil,fail(err)}
  if _,err=tx.ExecContext(ctx,"UPDATE license_activations SET revoked_at=COALESCE(revoked_at,now()),token_hash=NULL,token_expires_at=NULL WHERE license_id IN (SELECT id FROM licenses WHERE user_id=$1)",in.ID);err!=nil{return nil,fail(err)}
  if _,err=tx.ExecContext(ctx,"DELETE FROM license_challenges WHERE user_id=$1",in.ID);err!=nil{return nil,fail(err)}
  for _,q:=range []string{"DELETE FROM user_presence WHERE user_id=$1","DELETE FROM user_media WHERE user_id=$1","DELETE FROM user_relationships WHERE low_id=$1 OR high_id=$1","DELETE FROM user_notes WHERE user_id=$1 OR target_id=$1","DELETE FROM user_blocks WHERE user_id=$1 OR target_id=$1"}{if _,err=tx.ExecContext(ctx,q,in.ID);err!=nil{return nil,fail(err)}}
  if err=tx.Commit();err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})
 })
 huma.Register(api,op("PUT","/users/{id}/roles","assign-user-roles","Users",true),func(ctx context.Context,in *UserRolesInput)(*Response[domain.User],error){
  p,err:=s.admin(ctx,in.Authorization);if err!=nil{return nil,err};if p.User.ID==in.ID{return nil,huma.Error409Conflict("Cannot change your own roles")}
  tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291112)");err!=nil{return nil,fail(err)}
  var allowed bool;if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM user_roles ur JOIN roles r ON r.id=ur.role_id JOIN users u ON u.id=ur.user_id WHERE ur.user_id=$1 AND r.name='admin' AND u.deleted_at IS NULL)",p.User.ID).Scan(&allowed);err!=nil{return nil,fail(err)};if !allowed{return nil,huma.Error403Forbidden("Administrator required")}
  var id int64;if err=tx.QueryRowContext(ctx,"SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE",in.ID).Scan(&id);err!=nil{return nil,fail(err)}
  if _,err=tx.ExecContext(ctx,"DELETE FROM user_roles WHERE user_id=$1",id);err!=nil{return nil,fail(err)}
  for _,role:=range in.Body.RoleIDs{if role<1{return nil,huma.Error400BadRequest("Invalid role ID")};if _,err=tx.ExecContext(ctx,"INSERT INTO user_roles(user_id,role_id) VALUES($1,$2)",id,role);err!=nil{return nil,fail(err)}}
  if _,err=tx.ExecContext(ctx,"UPDATE users SET updated_at=now() WHERE id=$1",id);err!=nil{return nil,fail(err)}
  if err=tx.Commit();err!=nil{return nil,fail(err)};u,err:=s.Auth.User(ctx,id);if err!=nil{return nil,fail(err)};return good(u)
 })
}
