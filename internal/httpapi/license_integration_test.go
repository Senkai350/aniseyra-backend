package httpapi

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "sync"
 "testing"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/keygate"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)

func TestAccountBoundLicenseAndRelease(t *testing.T) {
 dsn := os.Getenv("TEST_DATABASE_URL")
 if dsn == "" { t.Skip("set TEST_DATABASE_URL") }
 ctx := context.Background()
 db, err := store.Open(ctx, dsn)
 if err != nil { t.Fatal(err) }
 defer db.Close()
 a := auth.Service{DB: db}
 if err = a.Bootstrap(ctx, "testadmin", "test-password-123"); err != nil { t.Fatal(err) }
 admin, err := a.Login(ctx, "testadmin", "test-password-123")
 if err != nil { t.Fatal(err) }
 defer a.Logout(ctx, "Bearer "+admin.Token)

 makeUser := func() domain.LoginResult {
  t.Helper()
  suffix, e := auth.RandomToken()
  if e != nil { t.Fatal(e) }
  u, e := a.Create(ctx, "license-"+strings.ToLower(suffix[:16]), "test-password-123")
  if e != nil { t.Fatal(e) }
  t.Cleanup(func(){
   // The disposable test DB is closed after all assertions; cleanup via a fresh connection.
   cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
   defer cancel()
   d,e:=store.Open(cleanup,dsn);if e!=nil{t.Error(e);return};defer d.Close()
   _,_=d.ExecContext(cleanup,"DELETE FROM licenses WHERE user_id=$1",u.ID)
   _,_=d.ExecContext(cleanup,"DELETE FROM users WHERE id=$1",u.ID)
  })
  session,e:=a.Login(ctx,u.Login,"test-password-123")
  if e!=nil{t.Fatal(e)}
  return session
 }
 owner, other := makeUser(), makeUser()
 pub, priv, err := ed25519.GenerateKey(rand.Reader)
 if err != nil { t.Fatal(err) }
 secret := make([]byte,32)
 if _,err=rand.Read(secret);err!=nil{t.Fatal(err)}
 licenseKey := "KG-TEST-ACCOUNT-BOUND"
 externalID,err:=auth.RandomToken();if err!=nil{t.Fatal(err)}
 var mu sync.Mutex
 var subject string
 activations := 0
 provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  mu.Lock();defer mu.Unlock()
  var body map[string]string
  if r.Method!="POST" || json.NewDecoder(r.Body).Decode(&body)!=nil || body["license_key"]!=licenseKey {http.NotFound(w,r);return}
  status:="active"
  switch r.URL.Path {
  case "/api/v1/license/activate":
   if body["identifier_type"]!="user"{http.Error(w,"wrong identifier type",400);return}
   activations++
   if subject!="" && subject!=body["identifier"]{http.Error(w,"already assigned",409);return}
   subject=body["identifier"];status="activated"
  case "/api/v1/license/verify":
   if subject==""||subject!=body["identifier"]{http.NotFound(w,r);return}
  default:http.NotFound(w,r);return
  }
  claims:=keygate.Claims{LicenseID:externalID,ProductID:"test-product",PlanID:"plan",Status:"active",Identifier:subject,Expires:time.Now().Add(time.Hour).Unix()}
  raw,_:=json.Marshal(claims);payload:=base64.RawURLEncoding.EncodeToString(raw)
  token:=payload+"."+base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv,[]byte(payload)))
  w.Header().Set("Content-Type","application/json")
  _=json.NewEncoder(w).Encode(map[string]any{"success":true,"data":map[string]string{"status":status,"token":token}})
 }))
 defer provider.Close()
 kg,err:=keygate.New(provider.URL,"","test-product",hex.EncodeToString(pub),hex.EncodeToString(secret))
 if err!=nil{t.Fatal(err)}
 s:=&Server{DB:db,Auth:a,Keygate:kg,StorageDir:t.TempDir()}
 handler:=s.Handler()
 call:=func(method,path,token,contentType string,body []byte,want int)*httptest.ResponseRecorder{
  t.Helper()
  req:=httptest.NewRequest(method,"/api/v1"+path,bytes.NewReader(body))
  if token!=""{req.Header.Set("Authorization","Bearer "+token)}
  if contentType!=""{req.Header.Set("Content-Type",contentType)}
  w:=httptest.NewRecorder();handler.ServeHTTP(w,req)
  if w.Code!=want{t.Fatalf("%s %s: got %d want %d: %s",method,path,w.Code,want,w.Body.String())}
  return w
 }
 payload,_:=json.Marshal(map[string]string{"key":licenseKey})
 call("POST",fmt.Sprintf("/users/%d/licenses",owner.User.ID),other.Token,"application/json",payload,403)
 w:=call("POST",fmt.Sprintf("/users/%d/licenses",owner.User.ID),admin.Token,"application/json",payload,200)
 var binding domain.License
 if err=json.Unmarshal(w.Body.Bytes(),&binding);err!=nil||binding.UserID!=owner.User.ID{t.Fatalf("bad binding: %v",err)}
 if strings.Contains(w.Body.String(),licenseKey){t.Fatal("license key exposed")}
 call("POST",fmt.Sprintf("/users/%d/licenses",other.User.ID),admin.Token,"application/json",payload,409)
 mu.Lock();calls:=activations;mu.Unlock()
 if calls!=1{t.Fatalf("duplicate activation reached Keygate: %d",calls)}
 w=call("GET","/licenses/me",owner.Token,"",nil,200)
 var statuses []domain.LicenseStatus
 if err=json.Unmarshal(w.Body.Bytes(),&statuses);err!=nil||len(statuses)!=1||!statuses[0].Valid{t.Fatalf("bad license status: %v %s",err,w.Body.String())}
 w=call("GET","/licenses/me",other.Token,"",nil,200)
 if err=json.Unmarshal(w.Body.Bytes(),&statuses);err!=nil||len(statuses)!=0{t.Fatal("foreign license leaked")}
 call("GET","/releases",other.Token,"",nil,403)

 version:=fmt.Sprintf("1.2.%d",time.Now().UnixNano())
 releaseBody,_:=json.Marshal(domain.ReleaseInput{Version:version,PatchNotes:"Test",Description:"Test release"})
 w=call("POST","/releases",admin.Token,"application/json",releaseBody,200)
 var release domain.Release
 if err=json.Unmarshal(w.Body.Bytes(),&release);err!=nil{t.Fatal(err)}
 defer db.ExecContext(ctx,"DELETE FROM releases WHERE id=$1",release.ID)
 artifact:=[]byte("signed-application-fixture")
 w=call("POST",fmt.Sprintf("/releases/%d/builds?platform=android&architecture=arm64&kind=apk&fileName=test.apk",release.ID),admin.Token,"application/octet-stream",artifact,200)
 var build domain.Build
 if err=json.Unmarshal(w.Body.Bytes(),&build);err!=nil{t.Fatal(err)}
 call("GET",fmt.Sprintf("/builds/%d/download",build.ID),owner.Token,"",nil,404)
 call("POST",fmt.Sprintf("/releases/%d/publish",release.ID),admin.Token,"",nil,200)
 w=call("GET",fmt.Sprintf("/builds/%d/download",build.ID),owner.Token,"",nil,200)
 if !bytes.Equal(w.Body.Bytes(),artifact){t.Fatal("download did not match uploaded artifact")}
 call("GET",fmt.Sprintf("/builds/%d/download",build.ID),other.Token,"",nil,403)
 call("GET","/updates/android/arm64?kind=apk&currentVersion=0.0.0",owner.Token,"",nil,200)
 call("POST",fmt.Sprintf("/licenses/%d/action",binding.ID),admin.Token,"application/json",[]byte("{\"action\":\"disable\"}"),200)
 call("GET",fmt.Sprintf("/builds/%d/download",build.ID),owner.Token,"",nil,403)
 call("DELETE",fmt.Sprintf("/users/%d",owner.User.ID),admin.Token,"",nil,200)
 call("POST",fmt.Sprintf("/users/%d/licenses",other.User.ID),admin.Token,"application/json",payload,409)
}
