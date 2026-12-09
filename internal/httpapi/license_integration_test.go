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
 "testing"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/licensing"
 "github.com/Senkai350/aniseyra-backend/internal/store"
 "github.com/gorilla/websocket"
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

 // A second independent licensed device uses the same room through the actual HTTP API.
 var otherLicense domain.License
 if err=json.Unmarshal(jsonCall("POST",fmt.Sprintf("/users/%d/licenses",other.User.ID),admin.Token,"",map[string]any{"planId":planID},200),&otherLicense);err!=nil{t.Fatal(err)}
 otherPath:=fmt.Sprintf("/licenses/%d",otherLicense.ID)
 var otherChallenge domain.Challenge
 if err=json.Unmarshal(jsonCall("POST",otherPath+"/challenge",other.Token,"",nil,200),&otherChallenge);err!=nil{t.Fatal(err)}
 otherPublic,otherPrivate,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
 otherProof:=map[string]string{"publicKey":hex.EncodeToString(otherPublic),"signature":hex.EncodeToString(ed25519.Sign(otherPrivate,[]byte("AniSeyra device activation v1:"+otherChallenge.Challenge))),"challenge":otherChallenge.Challenge,"label":"Phone","platform":"android"}
 var otherGrant domain.DeviceGrant
 if err=json.Unmarshal(jsonCall("POST",otherPath+"/activate",other.Token,"",otherProof,200),&otherGrant);err!=nil{t.Fatal(err)}
 partyCall:=func(token,device string,in partyRequest)partyResponse{
  t.Helper();var out partyResponse
  if e:=json.Unmarshal(jsonCall("POST","/party",token,device,in,200),&out);e!=nil{t.Fatal(e)}
  if out.ServerReceivedAt<=0||out.ServerTime<out.ServerReceivedAt{t.Fatal("invalid clock sample")}
  return out
 }
 roomID:=created.Room.ID
 foreign:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"poll",RoomID:roomID})
 if foreign.Room!=nil{t.Fatal("nonmember read room")}
 joined:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"join",Code:created.Room.Code})
 if joined.Room==nil||len(joined.Room.Members)!=2||!joined.Room.Waiting{t.Fatal("join failed",joined.Error)}
 epoch:=joined.Room.Epoch
 denied:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"seek",RoomID:roomID,Epoch:epoch,Position:20})
 if denied.Error==""{t.Fatal("guest seek bypassed permissions")}
 msg:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"chat",RoomID:roomID,Text:"Hello from Android"})
 if msg.Room==nil||len(msg.Room.Messages)!=1||msg.Room.Messages[0].UserID!=other.User.ID{t.Fatal("chat identity")}
 granted:=partyCall(owner.Token,grant.DeviceToken,partyRequest{Op:"admin",RoomID:roomID,UserID:other.User.ID,Admin:true})
 if granted.Error!=""||!granted.Room.member(other.User.ID).Admin{t.Fatal("grant room admin")}
 sought:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"seek",RoomID:roomID,Epoch:epoch,Position:20})
 if sought.Error!=""||sought.Room.Position!=20||sought.Room.Epoch==epoch{t.Fatal("shared seek",sought.Error)}
 epoch=sought.Room.Epoch
 at:=20.0
 ready:=partyRequest{Op:"ready",RoomID:roomID,Epoch:epoch,Ready:true,Status:"ready",Duration:120,ReadyPosition:&at}
 first:=partyCall(owner.Token,grant.DeviceToken,ready)
 if !first.Room.Waiting{t.Fatal("released before second client ready")}
 wrong:=10.0;ready.ReadyPosition=&wrong
 notReady:=partyCall(other.Token,otherGrant.DeviceToken,ready)
 if !notReady.Room.Waiting||notReady.Room.member(other.User.ID).Ready{t.Fatal("accepted wrong position")}
 ready.ReadyPosition=&at
 both:=partyCall(other.Token,otherGrant.DeviceToken,ready)
 if both.Room.Waiting{t.Fatal("barrier not released")}
 started:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"play",RoomID:roomID,Epoch:epoch,Playing:true})
 if !started.Room.Playing{t.Fatal("play not synchronized")}
 stopped:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"ready",RoomID:roomID,Epoch:epoch,Status:"buffering",Duration:120,Position:20})
 if !stopped.Room.Waiting||stopped.Room.Playing{t.Fatal("buffering did not pause room")}
 // Exercise the real network upgrade with independent licensed clients.
 server:=httptest.NewServer(h)
 defer server.Close()
 wsURL:="ws"+strings.TrimPrefix(server.URL,"http")+"/api/v1/party/ws/"+roomID
 dial:=func(token,device string,want int)*websocket.Conn{
  t.Helper()
  headers:=http.Header{"Authorization":[]string{"Bearer "+token},"X-Device-Token":[]string{device}}
  conn,response,e:=websocket.DefaultDialer.Dial(wsURL,headers)
  if want!=101{
   if conn!=nil{conn.Close();t.Fatal("unauthorized WebSocket upgraded")}
   if response==nil||response.StatusCode!=want{t.Fatal("unexpected WebSocket rejection",e)}
   response.Body.Close();return nil
  }
  if e!=nil{t.Fatal("WebSocket upgrade",e)}
  return conn
 }
 dial(owner.Token,"",403)
 ownerWS:=dial(owner.Token,grant.DeviceToken,101);defer ownerWS.Close()
 guestWS:=dial(other.Token,otherGrant.DeviceToken,101);defer guestWS.Close()
 readFrame:=func(conn *websocket.Conn,accept func(partyWSFrame,partyResponse)bool)partyResponse{
  t.Helper();_ = conn.SetReadDeadline(time.Now().Add(5*time.Second))
  for i:=0;i<20;i++{
   var frame partyWSFrame
   if e:=conn.ReadJSON(&frame);e!=nil{t.Fatal("WebSocket read",e)}
   var out partyResponse
   if e:=json.Unmarshal(frame.Response,&out);e!=nil{t.Fatal(e)}
   if accept(frame,out){return out}
  }
  t.Fatal("expected WebSocket frame not received");return partyResponse{}
 }
 stateFrame:=func(frame partyWSFrame,out partyResponse)bool{return frame.Type=="state"&&out.Room!=nil}
 readFrame(ownerWS,stateFrame);readFrame(guestWS,stateFrame)
 sendWS:=func(conn *websocket.Conn,id uint64,request partyRequest)partyResponse{
  t.Helper();request.RoomID=roomID
  if e:=conn.WriteJSON(partyWSRequest{ID:id,Request:request});e!=nil{t.Fatal(e)}
  return readFrame(conn,func(frame partyWSFrame,_ partyResponse)bool{return frame.Type=="reply"&&frame.ID==id})
 }
 reply:=sendWS(guestWS,1,partyRequest{Op:"chat",Text:"WebSocket message"})
 if reply.Error!=""||reply.Room==nil{t.Fatal("chat command rejected",reply.Error)}
 push:=readFrame(ownerWS,func(frame partyWSFrame,out partyResponse)bool{
  return frame.Type=="state"&&out.Room!=nil&&len(out.Room.Messages)==2
 })
 if push.Room.Messages[1].Text!="WebSocket message"{t.Fatal("chat broadcast missing")}
 clock:=sendWS(ownerWS,2,partyRequest{Op:"clock"})
 if clock.ServerTime<clock.ServerReceivedAt||clock.ServerReceivedAt<=0{t.Fatal("invalid WebSocket clock")}
 // A new connection supersedes an old one without removing membership.
 replacement:=dial(other.Token,otherGrant.DeviceToken,101);defer replacement.Close()
 readFrame(replacement,stateFrame)
 reply=sendWS(replacement,1,partyRequest{Op:"seek",Epoch:clock.Room.Epoch,Position:33})
 if reply.Error!=""||reply.Room.Position!=33{t.Fatal("reconnected guest cannot seek")}
 closed:=partyCall(owner.Token,grant.DeviceToken,partyRequest{Op:"leave",RoomID:roomID})
 if closed.Room!=nil{t.Fatal("party leave")}
 if result:=partyCall(other.Token,otherGrant.DeviceToken,partyRequest{Op:"poll",RoomID:roomID});result.Room!=nil{t.Fatal("room with one member remained open")}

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
