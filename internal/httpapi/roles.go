package httpapi
import (
 "context"
 "database/sql"
 "encoding/json"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/danielgtaylor/huma/v2"
)
type RoleBody struct{
 Name string `json:"name" minLength:"1" maxLength:"64" pattern:"^[a-z][a-z0-9_.-]*$"`
 Color string `json:"color,omitempty" pattern:"^#[0-9a-fA-F]{6}$"`
 Permissions []string `json:"permissions" maxItems:"32" uniqueItems:"true"`
}
type CreateRoleInput struct{AuthInput;Body RoleBody}
type UpdateRoleInput struct{IDInput;Body RoleBody}
const roleSQL=`SELECT r.id,r.name,r.color,r.created_at,r.updated_at,COALESCE((SELECT json_agg(permission_name ORDER BY permission_name) FROM role_permissions rp WHERE rp.role_id=r.id),'[]'::json) FROM roles r`
type rowScanner interface{Scan(...any)error}
func scanRole(r rowScanner)(domain.Role,error){var role domain.Role;var raw []byte;err:=r.Scan(&role.ID,&role.Name,&role.Color,&role.CreatedAt,&role.UpdatedAt,&raw);if err==nil{err=json.Unmarshal(raw,&role.Permissions)};return role,err}
func(s *Server) registerRoles(api huma.API){
 huma.Register(api,op("GET","/permissions","list-permissions","Roles",true),func(ctx context.Context,in *AuthInput)(*Response[[]domain.Permission],error){
  if _,err:=s.require(ctx,in.Authorization,"roles.read");err!=nil{return nil,err}
  rows,err:=s.DB.QueryContext(ctx,"SELECT name,created_at,updated_at FROM permissions ORDER BY name");if err!=nil{return nil,fail(err)};defer rows.Close()
  list:=[]domain.Permission{};for rows.Next(){var p domain.Permission;if err=rows.Scan(&p.Name,&p.CreatedAt,&p.UpdatedAt);err!=nil{return nil,fail(err)};list=append(list,p)};if err=rows.Err();err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("GET","/roles","list-roles","Roles",true),func(ctx context.Context,in *AuthInput)(*Response[[]domain.Role],error){
  if _,err:=s.require(ctx,in.Authorization,"roles.read");err!=nil{return nil,err};rows,err:=s.DB.QueryContext(ctx,roleSQL+" ORDER BY r.id");if err!=nil{return nil,fail(err)};defer rows.Close()
  list:=[]domain.Role{};for rows.Next(){r,e:=scanRole(rows);if e!=nil{return nil,fail(e)};list=append(list,r)};if err=rows.Err();err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("POST","/roles","create-role","Roles",true),func(ctx context.Context,in *CreateRoleInput)(*Response[domain.Role],error){
  if _,err:=s.admin(ctx,in.Authorization);err!=nil{return nil,err};return s.saveRole(ctx,0,in.Body)
 })
 huma.Register(api,op("PUT","/roles/{id}","update-role","Roles",true),func(ctx context.Context,in *UpdateRoleInput)(*Response[domain.Role],error){
  if _,err:=s.admin(ctx,in.Authorization);err!=nil{return nil,err};return s.saveRole(ctx,in.ID,in.Body)
 })
 huma.Register(api,op("DELETE","/roles/{id}","delete-role","Roles",true),func(ctx context.Context,in *IDInput)(*Response[domain.OK],error){
  if _,err:=s.admin(ctx,in.Authorization);err!=nil{return nil,err};res,err:=s.DB.ExecContext(ctx,"DELETE FROM roles WHERE id=$1 AND name NOT IN ('admin','user')",in.ID);if err!=nil{return nil,fail(err)};n,_:=res.RowsAffected();if n==0{return nil,huma.Error409Conflict("Role not found or protected")};return good(domain.OK{OK:true})
 })
}
func(s *Server) saveRole(ctx context.Context,id int64,body RoleBody)(*Response[domain.Role],error){
 if body.Name=="admin"||body.Name=="user"{return nil,huma.Error409Conflict("Built-in role is protected")}
 for _,p:=range body.Permissions{if p=="roles.write"{return nil,huma.Error400BadRequest("Role administration is reserved for administrators")}}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
 if id==0{color:=body.Color;if color==""{color="#8b8b94"};err=tx.QueryRowContext(ctx,"INSERT INTO roles(name,color) VALUES($1,$2) RETURNING id",body.Name,color).Scan(&id)}else{err=tx.QueryRowContext(ctx,"UPDATE roles SET name=$1,color=COALESCE(NULLIF($3,''),color) WHERE id=$2 AND name NOT IN ('admin','user') RETURNING id",body.Name,id,body.Color).Scan(&id)}
 if err==sql.ErrNoRows{return nil,huma.Error409Conflict("Role not found or protected")};if err!=nil{return nil,fail(err)}
 if _,err=tx.ExecContext(ctx,"DELETE FROM role_permissions WHERE role_id=$1",id);err!=nil{return nil,fail(err)}
 for _,p:=range body.Permissions{if _,err=tx.ExecContext(ctx,"INSERT INTO role_permissions(role_id,permission_name) VALUES($1,$2)",id,p);err!=nil{return nil,fail(err)}}
 role,err:=scanRole(tx.QueryRowContext(ctx,roleSQL+" WHERE r.id=$1",id));if err!=nil{return nil,fail(err)};if err=tx.Commit();err!=nil{return nil,fail(err)};return good(role)
}
