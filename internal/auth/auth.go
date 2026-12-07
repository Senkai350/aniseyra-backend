package auth

import (
 "context"
 "crypto/rand"
 "crypto/sha256"
 "database/sql"
 "encoding/base64"
 "encoding/json"
 "errors"
 "regexp"
 "strings"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "golang.org/x/crypto/bcrypt"
)

var ErrUnauthorized=errors.New("invalid credentials")
var loginPattern=regexp.MustCompile("^[a-z0-9_.-]{3,64}$")
var dummyHash,_=bcrypt.GenerateFromPassword([]byte("not-a-real-password"),12)
type Service struct{ DB *sql.DB }
type Principal struct { User domain.User; CI bool }
func (p Principal) Has(permission string)bool{if p.CI{return permission=="releases.write"};for _,s:=range p.User.Permissions{if s==permission{return true}};return false}
func (p Principal) Admin()bool{for _,r:=range p.User.Roles{if r=="admin"{return true}};return false}
func NormalizeLogin(s string)string{return strings.ToLower(strings.TrimSpace(s))}
func ValidLogin(s string)bool{return loginPattern.MatchString(s)}
func HashPassword(s string)([]byte,error){if len(s)<12||len(s)>72{return nil,errors.New("password must be 12-72 UTF-8 bytes")};return bcrypt.GenerateFromPassword([]byte(s),12)}
func RandomToken()(string,error){b:=make([]byte,32);if _,err:=rand.Read(b);err!=nil{return "",err};return base64.RawURLEncoding.EncodeToString(b),nil}
func TokenHash(s string)[]byte{h:=sha256.Sum256([]byte(s));return h[:]}
const userQuery=`SELECT u.id,u.login,u.created_at,u.updated_at,COALESCE(NULLIF(u.nickname,''),u.login),u.about_me,
 CASE WHEN EXISTS(SELECT 1 FROM user_media WHERE user_id=u.id AND kind='avatar') THEN '/api/v1/social/users/'||u.id||'/media/avatar' ELSE '' END,
 CASE WHEN EXISTS(SELECT 1 FROM user_media WHERE user_id=u.id AND kind='banner') THEN '/api/v1/social/users/'||u.id||'/media/banner' ELSE '' END,
 COALESCE((SELECT json_agg(r.name ORDER BY r.name) FROM roles r JOIN user_roles ur ON ur.role_id=r.id WHERE ur.user_id=u.id),'[]'::json),
 COALESCE((SELECT json_agg(x.name ORDER BY x.name) FROM (SELECT DISTINCT rp.permission_name AS name FROM role_permissions rp JOIN user_roles ur ON ur.role_id=rp.role_id WHERE ur.user_id=u.id)x),'[]'::json)
 FROM users u`
type scanner interface{Scan(...any)error}
func scanUser(row scanner)(domain.User,error){
 var u domain.User;var roles,perms []byte
 err:=row.Scan(&u.ID,&u.Login,&u.CreatedAt,&u.UpdatedAt,&u.Nickname,&u.AboutMe,&u.AvatarURL,&u.BannerURL,&roles,&perms);if err!=nil{return u,err}
 if err=json.Unmarshal(roles,&u.Roles);err!=nil{return u,err};err=json.Unmarshal(perms,&u.Permissions);return u,err
}
func (s Service) User(ctx context.Context,id int64)(domain.User,error){return scanUser(s.DB.QueryRowContext(ctx,userQuery+" WHERE u.id=$1 AND u.deleted_at IS NULL",id))}
func (s Service) Users(ctx context.Context,limit,offset int)([]domain.User,error){
 rows,err:=s.DB.QueryContext(ctx,userQuery+" WHERE u.deleted_at IS NULL ORDER BY u.id LIMIT $1 OFFSET $2",limit,offset);if err!=nil{return nil,err};defer rows.Close()
 items:=[]domain.User{};for rows.Next(){u,e:=scanUser(rows);if e!=nil{return nil,e};items=append(items,u)};return items,rows.Err()
}
func (s Service) Create(ctx context.Context,login,password string)(domain.User,error){
 hash,err:=HashPassword(password);if err!=nil{return domain.User{},err}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return domain.User{},err};defer tx.Rollback()
 var id int64
 if err=tx.QueryRowContext(ctx,"INSERT INTO users(login,password_hash) VALUES($1,$2) RETURNING id",NormalizeLogin(login),string(hash)).Scan(&id);err!=nil{return domain.User{},err}
 if _,err=tx.ExecContext(ctx,"INSERT INTO user_roles(user_id,role_id) SELECT $1,id FROM roles WHERE name='user'",id);err!=nil{return domain.User{},err}
 if err=tx.Commit();err!=nil{return domain.User{},err};return s.User(ctx,id)
}
func (s Service) Login(ctx context.Context,login,password string)(domain.LoginResult,error){
 var id int64;var hash []byte
 err:=s.DB.QueryRowContext(ctx,"SELECT id,password_hash FROM users WHERE login=$1 AND deleted_at IS NULL",NormalizeLogin(login)).Scan(&id,&hash)
 if err!=nil&&!errors.Is(err,sql.ErrNoRows){return domain.LoginResult{},err};missing:=errors.Is(err,sql.ErrNoRows);if missing{hash=dummyHash}
 if bcrypt.CompareHashAndPassword(hash,[]byte(password))!=nil||missing{return domain.LoginResult{},ErrUnauthorized}
 u,err:=s.User(ctx,id);if err!=nil{return domain.LoginResult{},err};token,err:=RandomToken();if err!=nil{return domain.LoginResult{},err};expires:=time.Now().UTC().Add(24*time.Hour)
 _,err=s.DB.ExecContext(ctx,"INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,$3)",TokenHash(token),id,expires)
 if err!=nil{return domain.LoginResult{},err};return domain.LoginResult{Token:token,ExpiresAt:expires,User:u},nil
}
func Bearer(header string)string{scheme,token,ok:=strings.Cut(header," ");if !ok||!strings.EqualFold(scheme,"Bearer")||strings.ContainsAny(token," \t\r\n"){return ""};return token}
func (s Service) Authenticate(ctx context.Context,header string)(Principal,error){
 token:=Bearer(header);if len(token)!=43{return Principal{},ErrUnauthorized};var id int64
 err:=s.DB.QueryRowContext(ctx,"SELECT user_id FROM sessions WHERE token_hash=$1 AND expires_at>now()",TokenHash(token)).Scan(&id)
 if errors.Is(err,sql.ErrNoRows){return Principal{},ErrUnauthorized};if err!=nil{return Principal{},err};u,err:=s.User(ctx,id)
 if errors.Is(err,sql.ErrNoRows){return Principal{},ErrUnauthorized};return Principal{User:u},err
}
func (s Service) Logout(ctx context.Context,header string)error{_,err:=s.DB.ExecContext(ctx,"DELETE FROM sessions WHERE token_hash=$1",TokenHash(Bearer(header)));return err}
func (s Service) Bootstrap(ctx context.Context,login,password string)error{
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291112)");err!=nil{return err}
 var exists bool
 if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM user_roles ur JOIN roles r ON r.id=ur.role_id JOIN users u ON u.id=ur.user_id WHERE r.name='admin' AND u.deleted_at IS NULL)").Scan(&exists);err!=nil{return err}
 if exists{return tx.Commit()}
 if !ValidLogin(NormalizeLogin(login)){return errors.New("set BOOTSTRAP_ADMIN_LOGIN and BOOTSTRAP_ADMIN_PASSWORD before first startup")}
 h,err:=HashPassword(password);if err!=nil{return err};var id int64
 if err=tx.QueryRowContext(ctx,"INSERT INTO users(login,password_hash) VALUES($1,$2) RETURNING id",NormalizeLogin(login),string(h)).Scan(&id);err!=nil{return err}
 if _,err=tx.ExecContext(ctx,"INSERT INTO user_roles(user_id,role_id) SELECT $1,id FROM roles WHERE name IN ('admin','user')",id);err!=nil{return err};return tx.Commit()
}
