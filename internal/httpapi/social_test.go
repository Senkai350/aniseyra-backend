package httpapi
import (
 "bytes"
 "context"
 "encoding/json"
 "encoding/base64"
 "image"
 "image/png"
 "fmt"
 "net/http/httptest"
 "os"
 "strings"
 "testing"
 "time"
 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)
func TestSocialPrivacy(t *testing.T){
 dsn:=os.Getenv("TEST_DATABASE_URL");if dsn==""{t.Skip("set TEST_DATABASE_URL")}
 ctx:=context.Background();db,err:=store.Open(ctx,dsn);if err!=nil{t.Fatal(err)};defer db.Close()
 a:=auth.Service{DB:db}
 create:=func()domain.LoginResult{
  t.Helper();r,e:=auth.RandomToken();if e!=nil{t.Fatal(e)}
  u,e:=a.Create(ctx,"social-"+strings.ToLower(r[:16]),"test-password-123");if e!=nil{t.Fatal(e)}
  t.Cleanup(func(){d,e:=store.Open(context.Background(),dsn);if e!=nil{t.Error(e);return};defer d.Close();_,_=d.Exec("DELETE FROM user_relationships WHERE low_id=$1 OR high_id=$1",u.ID);_,_=d.Exec("DELETE FROM users WHERE id=$1",u.ID)})
  login,e:=a.Login(ctx,u.Login,"test-password-123");if e!=nil{t.Fatal(e)};return login
 }
 owner,friend,stranger:=create(),create(),create()
 h:=(&Server{DB:db,Auth:a}).Handler()
 call:=func(method,path,token string,body any,want int)[]byte{
  t.Helper();var raw []byte;if body!=nil{raw,_=json.Marshal(body)}
  req:=httptest.NewRequest(method,"/api/v1/social"+path,bytes.NewReader(raw));if token!=""{req.Header.Set("Authorization","Bearer "+token)}
  if body!=nil{req.Header.Set("Content-Type","application/json")}
  // Test sessions use independent client IPs, as real clients typically do.
  w:=httptest.NewRecorder();h.ServeHTTP(w,req);if w.Code!=want{t.Fatalf("%s %s got %d want %d: %s",method,path,w.Code,want,w.Body.String())};return w.Body.Bytes()
 }
 path:=func(id int64)string{return fmt.Sprintf("/users/%d",id)}
 profile:=func(viewer domain.LoginResult,id int64)domain.SocialProfile{
  t.Helper();var p domain.SocialProfile;if e:=json.Unmarshal(call("GET",path(id),viewer.Token,nil,200),&p);e!=nil{t.Fatal(e)};return p
 }
 call("GET","/me","",nil,401)
 call("PUT","/me",owner.Token,domain.ProfileInput{Nickname:"Test nickname",AboutMe:"About me",Status:"online",ShareActivity:true},200)
 var picture bytes.Buffer;if err:=png.Encode(&picture,image.NewRGBA(image.Rect(0,0,16,32)));err!=nil{t.Fatal(err)}
 key:=strings.Repeat("a",64)
 call("POST","/presence",owner.Token,map[string]string{"title":"Test anime","episode":"Серия 3","source":"AniSource","dub":"AniDub","posterKey":key,"posterData":base64.StdEncoding.EncodeToString(picture.Bytes())},200)
 call("GET",path(owner.User.ID)+"/activity-poster",stranger.Token,nil,404)
 if p:=profile(stranger,owner.User.ID);p.ActivityTitle!=""||p.ActivitySource!=""||p.ActivityDub!=""||p.ActivityPosterURL!=""||p.Status!="offline"{t.Fatal("activity leaked to stranger")}
 call("POST",path(friend.User.ID)+"/relationship",owner.Token,map[string]string{"action":"request"},200)
 if p:=profile(friend,owner.User.ID);p.Relationship!="incoming"||p.ActivityTitle!=""{t.Fatal("pending request leaked activity")}
 call("POST",path(friend.User.ID)+"/relationship",owner.Token,map[string]string{"action":"accept"},409)
 call("POST",path(owner.User.ID)+"/relationship",friend.Token,map[string]string{"action":"accept"},200)
 if p:=profile(friend,owner.User.ID);p.Relationship!="friend"||p.ActivityTitle!="Test anime"||p.Nickname!="Test nickname"||p.ActivitySource!="AniSource"||p.ActivityDub!="AniDub"||!strings.HasPrefix(p.ActivityPosterURL,"/api/v1/social/users/")||len(p.Roles)==0{t.Fatalf("friend profile incorrect: %+v",p)}
 call("GET",path(owner.User.ID)+"/activity-poster",friend.Token,nil,200)
 call("POST","/presence",owner.Token,map[string]string{"title":"Test anime","episode":"Серия 3","source":"AniSource","dub":"AniDub","posterKey":key},200)
 call("GET",path(owner.User.ID)+"/activity-poster",friend.Token,nil,200)
 call("PUT",path(owner.User.ID)+"/note",friend.Token,map[string]string{"note":"private"},200)
 if p:=profile(friend,owner.User.ID);p.Note!="private"{t.Fatal("note missing")}
 if p:=profile(stranger,owner.User.ID);p.Note!=""{t.Fatal("note leaked")}
 if _,err=db.ExecContext(ctx,"UPDATE user_presence SET expires_at=$2 WHERE user_id=$1",owner.User.ID,time.Now().Add(-time.Minute));err!=nil{t.Fatal(err)}
 if p:=profile(friend,owner.User.ID);p.Status!="offline"||p.ActivityTitle!=""||p.ActivityPosterURL!=""{t.Fatal("expired presence still visible")}
 call("GET",path(owner.User.ID)+"/activity-poster",friend.Token,nil,404)
 call("POST",path(friend.User.ID)+"/relationship",owner.Token,map[string]string{"action":"block"},200)
 call("GET",path(owner.User.ID),friend.Token,nil,404)
 call("POST",path(owner.User.ID)+"/relationship",friend.Token,map[string]string{"action":"request"},404)
 call("POST",path(friend.User.ID)+"/relationship",owner.Token,map[string]string{"action":"unblock"},200)
 if p:=profile(friend,owner.User.ID);p.Relationship!="none"{t.Fatal("unblocking restored friendship")}
}
