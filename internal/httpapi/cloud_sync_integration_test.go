package httpapi
import (
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "net/http/httptest"
 "os"
 "strings"
 "testing"
 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)
func TestCloudSyncRevisionAndPrivacy(t *testing.T){
 dsn:=os.Getenv("TEST_DATABASE_URL");if dsn==""{t.Skip("set TEST_DATABASE_URL")}
 ctx:=context.Background();db,err:=store.Open(ctx,dsn);if err!=nil{t.Fatal(err)};defer db.Close()
 a:=auth.Service{DB:db}
 newUser:=func()domain.LoginResult{
  t.Helper();suffix,e:=auth.RandomToken();if e!=nil{t.Fatal(e)}
  u,e:=a.Create(ctx,"cloud-"+strings.ToLower(suffix[:16]),"test-password-123");if e!=nil{t.Fatal(e)}
  t.Cleanup(func(){d,e:=store.Open(context.Background(),dsn);if e!=nil{t.Error(e);return};defer d.Close();_,_=d.Exec("DELETE FROM users WHERE id=$1",u.ID)})
  login,e:=a.Login(ctx,u.Login,"test-password-123");if e!=nil{t.Fatal(e)};return login
 }
 owner,other:=newUser(),newUser()
 h:=(&Server{DB:db,Auth:a}).Handler()
 call:=func(method,path,token string,body any,want int)[]byte{
  t.Helper();var raw []byte;if body!=nil{raw,_=json.Marshal(body)}
  r:=httptest.NewRequest(method,"/api/v1/sync"+path,bytes.NewReader(raw));if token!=""{r.Header.Set("Authorization","Bearer "+token)}
  if body!=nil{r.Header.Set("Content-Type","application/json")}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=want{t.Fatalf("%s %s got %d want %d: %s",method,path,w.Code,want,w.Body.String())};return w.Body.Bytes()
 }
 result:=func(raw []byte)syncResult{t.Helper();var s syncResult;if e:=json.Unmarshal(raw,&s);e!=nil{t.Fatal(e)};return s}
 call("GET","/state","",nil,401)
 key:=`["folder","folder-planned"]`
 data:=json.RawMessage(`["folder-planned","Planned","planned",1,"2026-12-07T00:00:00Z"]`)
 input:=syncExchange{SchemaVersion:1,DeviceID:strings.Repeat("a",32),Platform:"windows",OperationID:strings.Repeat("b",32),BaseRevision:0,Changes:syncEntries{key:data}}
 r:=result(call("POST","/push",owner.Token,input,200));if !r.Accepted||r.Revision!=1||r.Entries!=nil{t.Fatal(r)}
 r=result(call("POST","/push",owner.Token,input,200));if !r.Accepted||r.Revision!=1||len(r.Entries)!=1{t.Fatal("retry was not idempotent",r)}
 input.DeviceID=strings.Repeat("c",32);input.OperationID=strings.Repeat("d",32);input.Platform="android"
 r=result(call("POST","/push",owner.Token,input,200));if r.Accepted||r.Revision!=1||len(r.Entries)!=1{t.Fatal("stale device did not rebase",r)}
 r=result(call("GET","/state",other.Token,nil,200));if r.Revision!=0||len(r.Entries)!=0{t.Fatal("account data leaked",r)}
 input.BaseRevision=1;input.Changes=syncEntries{key:json.RawMessage("null")}
 r=result(call("POST","/push",owner.Token,input,200));if !r.Accepted||r.Revision!=2{t.Fatal(r)}
 r=result(call("GET","/state",owner.Token,nil,200));if len(r.Entries)!=0{t.Fatal("deletion lost",r)}
 call("POST","/snapshots/1/restore",other.Token,nil,404)
 r=result(call("POST",fmt.Sprintf("/snapshots/%d/restore",1),owner.Token,nil,200))
 if r.Revision!=3||len(r.Entries)!=1{t.Fatal("restore failed",r)}
}
