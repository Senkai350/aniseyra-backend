package httpapi

import (
 "context"
 "crypto/subtle"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "log/slog"
 "net"
 "net/http"
 "reflect"
 "strings"
 "sync"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/licensing"
 "github.com/danielgtaylor/huma/v2"
 "github.com/danielgtaylor/huma/v2/adapters/humago"
 "github.com/jackc/pgx/v5/pgconn"
)
type Server struct{ DB *sql.DB; Auth auth.Service; Signer *licensing.Signer; StorageDir,PublishToken string; EnableDocs bool }
type AuthInput struct{ Authorization string `header:"Authorization" required:"false" hidden:"true"`; DeviceToken string `header:"X-Device-Token" required:"false" maxLength:"43"` }
type IDInput struct{ AuthInput; ID int64 `path:"id" minimum:"1"` }
type Page struct{ Limit int `query:"limit" default:"50" minimum:"1" maximum:"200"`; Offset int `query:"offset" default:"0" minimum:"0" maximum:"1000000"` }
type Response[T any] struct{ Body T }
func good[T any](value T)(*Response[T],error){
 b,err:=json.Marshal(value);if err!=nil{return nil,fail(err)};var data any;if err=json.Unmarshal(b,&data);err!=nil{return nil,fail(err)}
 registry:=huma.NewMapRegistry("#/components/schemas/",huma.DefaultSchemaNamer)
 schema:=huma.SchemaFromType(registry,reflect.TypeOf(value))
 result:=&huma.ValidateResult{}
 huma.Validate(registry,schema,huma.NewPathBuffer([]byte(""),0),huma.ModeReadFromServer,data,result)
 if len(result.Errors)>0{slog.Error("response schema validation failed","errors",len(result.Errors));return nil,huma.Error500InternalServerError("Invalid response")}
 return &Response[T]{Body:value},nil
}
func fail(err error)error{
 if err==nil{return nil}
 if errors.Is(err,sql.ErrNoRows){return huma.Error404NotFound("Not found")}
 if errors.Is(err,auth.ErrUnauthorized){return huma.Error401Unauthorized("Invalid credentials")}
 if errors.Is(err,licensing.ErrDenied){return huma.Error403Forbidden("License or device access denied")}
 if errors.Is(err,licensing.ErrConflict){return huma.Error409Conflict("License operation conflicts with current state")}
 if errors.Is(err,licensing.ErrInvalid){return huma.Error400BadRequest("Invalid licensing parameters")}
 var p *pgconn.PgError;if errors.As(err,&p){switch p.Code{case "23505":return huma.Error409Conflict("Already exists");case "23503","23514","22P02":return huma.Error400BadRequest("Invalid reference or value")}}
 slog.Error("internal request error","type",reflect.TypeOf(err).String());return huma.Error500InternalServerError("Internal error")
}
func(s *Server) principal(ctx context.Context,header string)(auth.Principal,error){
 p,err:=s.Auth.Authenticate(ctx,header);if err!=nil{return p,fail(err)};return p,nil
}
func(s *Server) require(ctx context.Context,header,permission string)(auth.Principal,error){
 p,err:=s.principal(ctx,header);if err!=nil{return p,err};if !p.Has(permission){return p,huma.Error403Forbidden("Permission denied")};return p,nil
}
func(s *Server) publisher(ctx context.Context,header string)(auth.Principal,error){
 token:=auth.Bearer(header)
 if len(s.PublishToken)>=32&&subtle.ConstantTimeCompare([]byte(token),[]byte(s.PublishToken))==1{return auth.Principal{CI:true},nil}
 return s.require(ctx,header,"releases.write")
}
func(s *Server) admin(ctx context.Context,header string)(auth.Principal,error){
 p,err:=s.principal(ctx,header);if err!=nil{return p,err};if !p.Admin(){return p,huma.Error403Forbidden("Administrator required")};return p,nil
}
func op(method,path,id,tag string,secure bool)huma.Operation{
 o:=huma.Operation{Method:method,Path:"/api/v1"+path,OperationID:id,Summary:strings.ReplaceAll(id,"-"," "),Tags:[]string{tag}}
 if secure{o.Security=[]map[string][]string{{"bearer":{}}}}
 return o
}
func(s *Server) Handler()http.Handler{
 mux:=http.NewServeMux();cfg:=huma.DefaultConfig("AniSeyra API","1.0.0")
 cfg.Components.SecuritySchemes=map[string]*huma.SecurityScheme{"bearer":{Type:"http",Scheme:"bearer"}}
 if !s.EnableDocs{cfg.DocsPath="";cfg.OpenAPIPath="";cfg.SchemasPath=""}
 api:=humago.New(mux,cfg);s.registerUsers(api);s.registerRoles(api);s.registerReleases(api);s.registerLicenses(api);s.registerSocial(api);s.registerSync(mux);s.registerParty(mux)
 huma.Register(api,op("GET","/health","health","System",false),func(ctx context.Context,_ *struct{})(*Response[map[string]string],error){
  if err:=s.DB.PingContext(ctx);err!=nil{return nil,huma.Error503ServiceUnavailable("Database unavailable")};return good(map[string]string{"status":"ok"})
 })
 if s.EnableDocs{
  mux.HandleFunc("GET /swagger",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","text/html; charset=utf-8");_,_=w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>AniSeyra Swagger</title><link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.18.2/swagger-ui.css"></head><body><div id="swagger-ui"></div><script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.18.2/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:'/openapi.json',dom_id:'#swagger-ui',persistAuthorization:false})</script></body></html>`))})
 }
 return s.middleware(mux)
}
type counter struct{ N int; Until time.Time }
func(s *Server) middleware(next http.Handler)http.Handler{
 var mu sync.Mutex;limits:=map[string]counter{};uploads:=make(chan struct{},2)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("Cache-Control","no-store");w.Header().Set("Referrer-Policy","no-referrer")
  if strings.HasPrefix(r.URL.Path,"/api/v1/"){
   host,_,err:=net.SplitHostPort(r.RemoteAddr);if err!=nil{host=r.RemoteAddr}
   sensitive:=strings.HasPrefix(r.URL.Path,"/api/v1/auth/")||strings.HasPrefix(r.URL.Path,"/api/v1/licenses")
   if sensitive&&r.Method=="POST"{
    now:=time.Now();mu.Lock();for k,v:=range limits{if now.After(v.Until){delete(limits,k)}}
    v:=limits[host];if now.After(v.Until){v=counter{Until:now.Add(time.Minute)}}
    if v.N>=20||len(limits)>=10000&&v.N==0{mu.Unlock();http.Error(w,"Too many requests",429);return};v.N++;limits[host]=v;mu.Unlock()
   }
   if strings.HasPrefix(r.URL.Path,"/api/v1/social/")&&(r.Method=="POST"||r.Method=="PUT"){
    token:=auth.Bearer(r.Header.Get("Authorization"))
    if len(token)!=43{http.Error(w,"Authorization required",401);return}
    // Separate account-session quota from the IP-level authentication limit.
    key:=fmt.Sprintf("social:%x",auth.TokenHash(token))
    now:=time.Now();mu.Lock();for k,v:=range limits{if now.After(v.Until){delete(limits,k)}}
    v:=limits[key];if now.After(v.Until){v=counter{Until:now.Add(time.Minute)}}
    if v.N>=60||len(limits)>=10000&&v.N==0{mu.Unlock();http.Error(w,"Too many requests",429);return};v.N++;limits[key]=v;mu.Unlock()
    if strings.HasPrefix(r.URL.Path,"/api/v1/social/me/media/"){
     if _,err:=s.principal(r.Context(),r.Header.Get("Authorization"));err!=nil{http.Error(w,"Authorization required",401);return}
     select{case uploads<-struct{}{}:defer func(){<-uploads}();default:http.Error(w,"Upload capacity reached",429);return}
    }
   }
   if r.Method=="POST"&&strings.HasSuffix(r.URL.Path,"/builds"){
    if _,err:=s.publisher(r.Context(),r.Header.Get("Authorization"));err!=nil{http.Error(w,"Upload authorization required",403);return}
    select{case uploads<-struct{}{}:defer func(){<-uploads}();default:http.Error(w,"Upload capacity reached",429);return}
   }
  }
  next.ServeHTTP(w,r)
 })
}
