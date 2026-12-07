package httpapi

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "testing"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)
func TestVersion(t *testing.T){
 for _,v:=range []string{"1.2.3","1.2.3-beta.1","0.0.1+build.2"}{if !validVersion(v){t.Fatalf("invalid: %s",v)}}
 for _,v:=range []string{"1","1.2","v1.2.3","01.2.3","1.2.3-01","1.2.3+"}{if validVersion(v){t.Fatalf("accepted: %s",v)}}
}
func TestOpenAPI(t *testing.T){
 s:=&Server{EnableDocs:true};h:=s.Handler()
 w:=httptest.NewRecorder();h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/openapi.json",nil))
 if w.Code!=200{t.Fatalf("OpenAPI: %d",w.Code)}
 var doc struct{Paths map[string]map[string]any}
 if err:=json.Unmarshal(w.Body.Bytes(),&doc);err!=nil{t.Fatal(err)}
 for _,p:=range []string{"/api/v1/auth/register","/api/v1/users/options","/api/v1/releases","/api/v1/users/{id}/licenses","/api/v1/builds/{id}/download","/api/v1/updates/{platform}/{architecture}"}{if len(doc.Paths[p])==0{t.Fatalf("missing route %s",p)}}
 if _,err:=good(domain.User{});err==nil{t.Fatal("invalid outgoing user accepted")}
}
func TestPostgresAuth(t *testing.T){
 dsn:=os.Getenv("TEST_DATABASE_URL");if dsn==""{t.Skip("set TEST_DATABASE_URL")}
 ctx:=context.Background();db,err:=store.Open(ctx,dsn);if err!=nil{t.Fatal(err)};defer db.Close()
 a:=auth.Service{DB:db};if err=a.Bootstrap(ctx,"testadmin","test-password-123");err!=nil{t.Fatal(err)}
 suffix,err:=auth.RandomToken();if err!=nil{t.Fatal(err)}
 u,err:=a.Create(ctx,"user-"+suffix[:12],"test-password-123");if err!=nil{t.Fatal(err)}
 defer db.ExecContext(ctx,"DELETE FROM users WHERE id=$1",u.ID)
 login,err:=a.Login(ctx,u.Login,"test-password-123");if err!=nil{t.Fatal(err)}
 p,err:=a.Authenticate(ctx,"Bearer "+login.Token);if err!=nil{t.Fatal(err)}
 if p.Has("releases.write")||p.Admin(){t.Fatal("registration granted admin privileges")}
 s:=&Server{DB:db,Auth:a,StorageDir:t.TempDir(),EnableDocs:true}
 h:=s.Handler();req:=httptest.NewRequest(http.MethodGet,"/api/v1/releases",nil);req.Header.Set("Authorization","Bearer "+login.Token)
 w:=httptest.NewRecorder();h.ServeHTTP(w,req);if w.Code!=403{t.Fatalf("unlicensed account got %d: %s",w.Code,w.Body.String())}
 req=httptest.NewRequest(http.MethodGet,"/api/v1/users/options?q="+u.Login,nil);req.Header.Set("Authorization","Bearer "+login.Token)
 w=httptest.NewRecorder();h.ServeHTTP(w,req);if w.Code!=403{t.Fatalf("regular account can search users: %d",w.Code)}
 admin,err:=a.Login(ctx,"testadmin","test-password-123");if err!=nil{t.Fatal(err)};defer a.Logout(ctx,"Bearer "+admin.Token)
 req=httptest.NewRequest(http.MethodGet,"/api/v1/users/options?q="+u.Login,nil);req.Header.Set("Authorization","Bearer "+admin.Token)
 w=httptest.NewRecorder();h.ServeHTTP(w,req);var options []UserOption
 if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&options)!=nil||len(options)!=1||options[0].ID!=u.ID{t.Fatalf("user search failed: %d %s",w.Code,w.Body.String())}
 if err=a.Logout(ctx,"Bearer "+login.Token);err!=nil{t.Fatal(err)}
 if _,err=a.Authenticate(ctx,"Bearer "+login.Token);err==nil{t.Fatal("logout did not revoke session")}
}
