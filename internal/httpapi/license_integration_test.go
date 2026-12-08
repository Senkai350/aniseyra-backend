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

 "net/http/httptest"
 "os"
 "strings"
 "testing"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/licensing"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)

func TestNativeLicenseLifecycle(t *testing.T) {
 dsn:=os.Getenv("TEST_DATABASE_URL");if dsn==""{t.Skip("set TEST_DATABASE_URL")}
 ctx:=context.Background();db,err:=store.Open(ctx,dsn);if err!=nil{t.Fatal(err)};defer db.Close()
 a:=auth.Service{DB:db}
 if err=a.Bootstrap(ctx,"testadmin","test-password-123");err!=nil{t.Fatal(err)}
 admin,err:=a.Login(ctx,"testadmin","test-password-123");if err!=nil{t.Fatal(err)}
 defer a.Logout(ctx,"Bearer "+admin.Token)
 newUser:=func()domain.LoginResult{
  t.Helper()
  suffix,e:=auth.RandomToken();if e!=nil{t.Fatal(e)}
  u,e:=a.Create(ctx,"native-"+strings.ToLower(suffix[:16]),"test-password-123");if e!=nil{t.Fatal(e)}
  t.Cleanup(func(){
   c,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
   d,e:=store.Open(c,dsn);if e!=nil{t.Error(e);return};defer d.Close()
   _,_=d.ExecContext(c,"DELETE FROM licenses WHERE user_id=$1",u.ID)
   _,_=d.ExecContext(c,"DELETE FROM users WHERE id=$1",u.ID)
  })
  session,e:=a.Login(ctx,u.Login,"test-password-123");if e!=nil{t.Fatal(e)};return session
 }
 owner,other:=newUser(),newUser()
 seed:=make([]byte,32);if _,err=rand.Read(seed);err!=nil{t.Fatal(err)}
 signer,err:=licensing.NewSigner(hex.EncodeToString(seed));if err!=nil{t.Fatal(err)}
 s:=&Server{DB:db,Auth:a,Signer:signer,StorageDir:t.TempDir()}
 h:=s.Handler()
 call:=func(method,path,token,device,contentType string,body []byte,want int)[]byte{
  t.Helper();r:=httptest.NewRequest(method,"/api/v1"+path,bytes.NewReader(body))
  if token!=""{r.Header.Set("Authorization","Bearer "+token)}
  if device!=""{r.Header.Set("X-Device-Token",device)}
  if contentType!=""{r.Header.Set("Content-Type",contentType)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=want{t.Fatalf("%s %s got %d want %d: %s",method,path,w.Code,want,w.Body.String())}
  return w.Body.Bytes()
 }
 jsonCall:=func(method,path,token,device string,body any,want int)[]byte{
  t.Helper();var raw []byte;if body!=nil{raw,_=json.Marshal(body)};return call(method,path,token,device,"application/json",raw,want)
 }
 var plans []domain.LicensePlan
 if err=json.Unmarshal(jsonCall("GET","/license-plans",admin.Token,"",nil,200),&plans);err!=nil{t.Fatal(err)}
 var planID int64
 for _,p:=range plans{if p.Name=="Trial"{planID=p.ID}}
 if planID==0{t.Fatal("missing default trial plan")}
 issuePath:=fmt.Sprintf("/users/%d/licenses",owner.User.ID)
 jsonCall("POST",issuePath,other.Token,"",map[string]any{"planId":planID},403)
 var lic domain.License
 if err=json.Unmarshal(jsonCall("POST",issuePath,admin.Token,"",map[string]any{"planId":planID},200),&lic);err!=nil{t.Fatal(err)}
 if lic.UserID!=owner.User.ID||lic.Status!="active"||lic.MaxDevices==nil||*lic.MaxDevices!=1{t.Fatal("wrong license terms")}
 if _,err=db.ExecContext(ctx,"UPDATE licenses SET user_id=$1 WHERE id=$2",other.User.ID,lic.ID);err==nil{t.Fatal("ownership changed")}
 path:=fmt.Sprintf("/licenses/%d",lic.ID)
 jsonCall("POST",path+"/challenge",other.Token,"",nil,403)
 jsonCall("GET",path+"/devices",other.Token,"",nil,404)
 jsonCall("GET","/releases",owner.Token,"",nil,403)
 var statuses []domain.LicenseStatus
 if err=json.Unmarshal(jsonCall("GET","/licenses/me",other.Token,"",nil,200),&statuses);err!=nil||len(statuses)!=0{t.Fatal("foreign license leaked")}
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 proof:=func(public ed25519.PublicKey,private ed25519.PrivateKey)map[string]string{
  t.Helper();var ch domain.Challenge
  if e:=json.Unmarshal(jsonCall("POST",path+"/challenge",owner.Token,"",nil,200),&ch);e!=nil{t.Fatal(e)}
  sig:=ed25519.Sign(private,[]byte("AniSeyra device activation v1:"+ch.Challenge))
  return map[string]string{"publicKey":hex.EncodeToString(public),"signature":hex.EncodeToString(sig),"challenge":ch.Challenge,"label":"PC","platform":"windows"}
 }
 p:=proof(pub,priv)
 var grant domain.DeviceGrant
 if err=json.Unmarshal(jsonCall("POST",path+"/activate",owner.Token,"",p,200),&grant);err!=nil{t.Fatal(err)}
 if grant.DeviceToken==""||grant.OfflineToken==""{t.Fatal("missing grants")}
 payload,signature,ok:=strings.Cut(grant.OfflineToken,".")
 rawSig,e:=base64.RawURLEncoding.DecodeString(signature)
 if !ok||e!=nil||!ed25519.Verify(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey),[]byte(payload),rawSig){t.Fatal("bad offline signature")}
 jsonCall("POST",path+"/activate",owner.Token,"",p,403)
 pub2,priv2,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 jsonCall("POST",path+"/activate",owner.Token,"",proof(pub2,priv2),409)
 jsonCall("GET","/releases",other.Token,grant.DeviceToken,nil,403)
 jsonCall("GET","/releases",owner.Token,grant.DeviceToken,nil,200)
 // Watch party access is tied to both account and current device grant.
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 createParty:=partyRequest{Op:"create",Media:media,Speed:1}
 jsonCall("POST","/party","","",createParty,401)
 jsonCall("POST","/party",owner.Token,"",createParty,403)
 jsonCall("POST","/party",other.Token,grant.DeviceToken,createParty,403)
 var created partyResponse
 if err=json.Unmarshal(jsonCall("POST","/party",owner.Token,grant.DeviceToken,createParty,200),&created);err!=nil||created.Room==nil||created.Room.OwnerID!=owner.User.ID||len(created.Room.Code)!=6{t.Fatal("party creation",err,created.Error)}
 var closed partyResponse
 if err=json.Unmarshal(jsonCall("POST","/party",owner.Token,grant.DeviceToken,partyRequest{Op:"leave",RoomID:created.Room.ID},200),&closed);err!=nil||closed.Room!=nil{t.Fatal("party leave",err)}
 var release domain.Release
 if err=json.Unmarshal(jsonCall("POST","/releases",admin.Token,"",domain.ReleaseInput{Version:fmt.Sprintf("1.2.%d",time.Now().UnixNano()),Description:"Test",PatchNotes:"Test"},200),&release);err!=nil{t.Fatal(err)}
 defer db.ExecContext(ctx,"DELETE FROM releases WHERE id=$1",release.ID)
 artifact:=[]byte("test artifact")
 var build domain.Build
 upload:=fmt.Sprintf("/releases/%d/builds?platform=android&architecture=arm64&kind=apk&fileName=test.apk",release.ID)
 if err=json.Unmarshal(call("POST",upload,admin.Token,"","application/octet-stream",artifact,200),&build);err!=nil{t.Fatal(err)}
 download:=fmt.Sprintf("/builds/%d/download",build.ID)
 call("GET",download,owner.Token,grant.DeviceToken,"",nil,404)
 jsonCall("POST",fmt.Sprintf("/releases/%d/publish",release.ID),admin.Token,"",nil,200)
 if !bytes.Equal(call("GET",download,owner.Token,grant.DeviceToken,"",nil,200),artifact){t.Fatal("wrong downloaded bytes")}
 call("GET",download,other.Token,grant.DeviceToken,"",nil,403)
 jsonCall("POST",path+"/action",admin.Token,"",map[string]string{"action":"suspend"},200)
 call("GET",download,owner.Token,grant.DeviceToken,"",nil,403)
 jsonCall("POST",path+"/action",admin.Token,"",map[string]string{"action":"reinstate"},200)
 if err=json.Unmarshal(jsonCall("POST",path+"/activate",owner.Token,"",proof(pub,priv),200),&grant);err!=nil{t.Fatal(err)}
 jsonCall("DELETE",fmt.Sprintf("%s/devices/%d",path,grant.Activation.ID),owner.Token,"",nil,200)
 call("GET",download,owner.Token,grant.DeviceToken,"",nil,403)
 if err=json.Unmarshal(jsonCall("POST",path+"/activate",owner.Token,"",proof(pub2,priv2),200),&grant);err!=nil{t.Fatal(err)}
 jsonCall("PUT",path+"/terms",admin.Token,"",map[string]any{"expiresAt":time.Now().UTC().Add(-time.Hour),"maxDevices":1},200)
 jsonCall("POST",path+"/challenge",owner.Token,"",nil,403)
 jsonCall("POST",path+"/action",admin.Token,"",map[string]string{"action":"revoke"},200)
 jsonCall("POST",path+"/action",admin.Token,"",map[string]string{"action":"reinstate"},409)
 jsonCall("GET",path+"/events",admin.Token,"",nil,200)
 jsonCall("DELETE",fmt.Sprintf("/users/%d",owner.User.ID),admin.Token,"",nil,200)
 jsonCall("GET","/licenses/me",owner.Token,"",nil,401)
}
