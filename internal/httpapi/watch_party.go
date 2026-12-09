
package httpapi

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "math"
 "math/big"
 "net/http"
 "sort"
 "strings"
 "sync"
 "time"
)

const partyMaxMembers = 12
const partyMaxRooms = 1000
const partyHeartbeat = 25*time.Second
const partyPrepareTimeout = 2*time.Minute

type partyModule struct {
 ID string `json:"id"`
 Version string `json:"version"`
 RepositoryID string `json:"repositoryId"`
 AuthorKey string `json:"authorKey"`
}
type partyMedia struct {
 SourceID string `json:"sourceId"`
 ReleaseID string `json:"releaseId"`
 EpisodeID string `json:"episodeId"`
 EpisodeNumber float64 `json:"episodeNumber"`
 Title string `json:"title"`
 PlayerID string `json:"playerId"`
 Protocol string `json:"protocol"`
 Label *string `json:"label"`
 DubID string `json:"dubId"`
 DubName string `json:"dubName"`
 Language *string `json:"language"`
 Modules []partyModule `json:"modules"`
}
type partyPermissions struct {
 Play bool `json:"play"`
 Seek bool `json:"seek"`
 Speed bool `json:"speed"`
 Media bool `json:"media"`
}
type partyMember struct {
 ID int64 `json:"id"`
 Nickname string `json:"nickname"`
 Admin bool `json:"admin"`
 Ready bool `json:"ready"`
 Duration float64 `json:"duration"`
 Status string `json:"status"`
 lastSeen time.Time
 socket *partySocket
}
type partyMessage struct {
 ID uint64 `json:"id"`
 UserID int64 `json:"userId"`
 Nickname string `json:"nickname"`
 Text string `json:"text"`
 At int64 `json:"at"`
}
type partyRoom struct {
 ID string `json:"id"`
 Code string `json:"code"`
 OwnerID int64 `json:"ownerId"`
 Permissions partyPermissions `json:"permissions"`
 Media partyMedia `json:"media"`
 Members []*partyMember `json:"members"`
 Messages []partyMessage `json:"messages"`
 Revision uint64 `json:"revision"`
 Epoch uint64 `json:"epoch"`
 MediaRevision uint64 `json:"mediaRevision"`
 Position float64 `json:"position"`
 Speed float64 `json:"speed"`
 Playing bool `json:"playing"`
 WantPlay bool `json:"wantPlay"`
 Waiting bool `json:"waiting"`
 StartAt int64 `json:"startAt"`
 Duration float64 `json:"duration"`
 joined bool
 createdAt time.Time
 barrierAt time.Time
 changed chan struct{}
}
type partyRequest struct {
 Op string `json:"op"`
 RoomID string `json:"roomId"`
 Code string `json:"code"`
 Epoch uint64 `json:"epoch"`
 Since uint64 `json:"since"`
 Media *partyMedia `json:"media"`
 Permissions *partyPermissions `json:"permissions"`
 Position float64 `json:"position"`
 ReadyPosition *float64 `json:"readyPosition,omitempty"`
 Speed float64 `json:"speed"`
 Playing bool `json:"playing"`
 Ready bool `json:"ready"`
 Duration float64 `json:"duration"`
 Status string `json:"status"`
 UserID int64 `json:"userId"`
 Admin bool `json:"admin"`
 Text string `json:"text"`
}
type partyResponse struct {
 Room *partyRoom `json:"room"`
 ServerTime int64 `json:"serverTime"`
 ServerReceivedAt int64 `json:"serverReceivedAt"`
 Error string `json:"error,omitempty"`
}
type partyQuota struct { at time.Time; requests, joins, messages int }
type partyHub struct {
 mu sync.Mutex
 rooms map[string]*partyRoom
 codes map[string]string
 users map[int64]string
 quotas map[int64]partyQuota
}
func newPartyHub()*partyHub {return &partyHub{rooms:map[string]*partyRoom{},codes:map[string]string{},users:map[int64]string{},quotas:map[int64]partyQuota{}}}
func partyID(s string)bool {return len(s)>0&&len(s)<=512&&!strings.Contains(s,"://")&&!strings.ContainsAny(s,"\r\n\x00")}
func partyFinite(v float64)bool{return !math.IsNaN(v)&&!math.IsInf(v,0)}
func partyValidMedia(m *partyMedia)bool {
 if m==nil||!partyID(m.SourceID)||!partyID(m.ReleaseID)||!partyID(m.EpisodeID)||!partyID(m.PlayerID)||!partyID(m.DubID)||!partyID(m.Protocol)||len(m.DubName)==0||len(m.DubName)>512||len(m.Title)>512||!partyFinite(m.EpisodeNumber)||m.EpisodeNumber<0||len(m.Modules)<1||len(m.Modules)>16{return false}
 if m.Label!=nil&&len(*m.Label)>512||m.Language!=nil&&len(*m.Language)>32{return false}
 ids:=map[string]bool{}
 for _,v:=range m.Modules {
  if !partyID(v.ID)||ids[v.ID]||len(v.Version)==0||len(v.Version)>64||len(v.RepositoryID)>128||len(v.AuthorKey)>512{return false};ids[v.ID]=true
 }
 return ids[m.SourceID]&&ids[m.PlayerID]
}
func partyCode() (string,error) {n,e:=rand.Int(rand.Reader,big.NewInt(1000000));if e!=nil{return "",e};return fmt.Sprintf("%06d",n.Int64()),nil}
func partyRandomID()(string,error){b:=make([]byte,16);if _,e:=rand.Read(b);e!=nil{return "",e};return hex.EncodeToString(b),nil}
func(r *partyRoom) member(uid int64)*partyMember{for _,m:=range r.Members{if m.ID==uid{return m}};return nil}
func(r *partyRoom) bump(){r.Revision++;close(r.changed);r.changed=make(chan struct{})}
func(r *partyRoom) position(now time.Time)float64{
 p:=r.Position
 if r.Playing&&now.UnixMilli()>r.StartAt {p+=float64(now.UnixMilli()-r.StartAt)/1000*r.Speed}
 if r.Duration>0 {p=math.Min(p,math.Max(0,r.Duration-.25))}
 return p
}
func(r *partyRoom) barrier(now time.Time,position float64){
 r.Position=math.Max(0,position);r.Playing=false;r.StartAt=0;r.Waiting=true;r.Epoch++;r.barrierAt=now
 for _,m:=range r.Members{m.Ready=false;m.Status="preparing"}
 r.bump()
}
func(r *partyRoom) maybeStart(now time.Time){
 if !r.Waiting||len(r.Members)<2{return}
 for _,m:=range r.Members{if !m.Ready{return}}
 if r.Duration==0{if owner:=r.member(r.OwnerID);owner!=nil{r.Duration=owner.Duration}}
 for _,m:=range r.Members{if math.Abs(m.Duration-r.Duration)>2 {m.Ready=false;m.Status="error";r.bump();return}}
 r.Waiting=false;r.Playing=r.WantPlay;r.StartAt=0
 if r.Playing {r.StartAt=now.Add(time.Second).UnixMilli()}
 r.bump()
}
func(h *partyHub) closeRoom(r *partyRoom){
 for _,m:=range r.Members{delete(h.users,m.ID)}
 delete(h.rooms,r.ID);delete(h.codes,r.Code);r.bump()
}
func(h *partyHub) remove(r *partyRoom,uid int64,now time.Time){
 for i,m:=range r.Members{if m.ID==uid{r.Members=append(r.Members[:i],r.Members[i+1:]...);delete(h.users,uid);break}}
 if len(r.Members)==0||r.joined&&len(r.Members)<2 {h.closeRoom(r);return}
 if r.OwnerID==uid{
  n,e:=rand.Int(rand.Reader,big.NewInt(int64(len(r.Members))));i:=0;if e==nil{i=int(n.Int64())}
  r.OwnerID=r.Members[i].ID;r.Members[i].Admin=true
 }
 r.bump();r.maybeStart(now)
}
func(h *partyHub) prune(now time.Time){
 for _,r:=range h.rooms {
  if !r.joined&&now.Sub(r.createdAt)>5*time.Minute{h.closeRoom(r);continue}
  if r.Playing&&r.Duration>0&&r.position(now)>=math.Max(0,r.Duration-.25){
   r.Position=math.Max(0,r.Duration-.25);r.Playing=false;r.WantPlay=false;r.StartAt=0;r.bump()
  }
  for _,m:=range append([]*partyMember(nil),r.Members...){
   if now.Sub(m.lastSeen)>partyHeartbeat||(r.joined&&r.Waiting&&!m.Ready&&now.Sub(r.barrierAt)>partyPrepareTimeout){
    h.remove(r,m.ID,now);if h.rooms[r.ID]==nil{break}
   }
  }
 }
 for id,q:=range h.quotas{if now.Sub(q.at)>time.Minute{delete(h.quotas,id)}}
}
func(h *partyHub) quota(uid int64,op string,now time.Time)bool{
 q:=h.quotas[uid];if now.Sub(q.at)>time.Minute{q=partyQuota{at:now}}
 if q.requests>=240||((op=="join"||op=="create")&&q.joins>=10)||(op=="chat"&&q.messages>=30)||len(h.quotas)>=20000&&q.requests==0{return false}
 q.requests++;if op=="join"||op=="create"{q.joins++};if op=="chat"{q.messages++};h.quotas[uid]=q;return true
}
// Caller holds the hub mutex. Never trust a client supplied identity or role.
func(h *partyHub) create(uid int64,nick string,in partyRequest,now time.Time)(*partyRoom,string){
 if h.users[uid]!=""{return nil,"Сначала выйдите из текущей комнаты"}
 if len(h.rooms)>=partyMaxRooms{return nil,"Слишком много комнат"}
 if !partyValidMedia(in.Media)||!partyFinite(in.Position)||in.Position<0||in.Position>86400||!partyFinite(in.Speed)||in.Speed<.25||in.Speed>4{return nil,"Некорректные параметры видео"}
 var code string
 for i:=0;i<32;i++{c,e:=partyCode();if e!=nil{return nil,"Не удалось создать код"};if h.codes[c]==""{code=c;break}}
 id,e:=partyRandomID();if e!=nil||code==""{return nil,"Не удалось создать комнату"}
 r:=&partyRoom{ID:id,Code:code,OwnerID:uid,Media:*in.Media,Members:[]*partyMember{{ID:uid,Nickname:nick,Admin:true,Status:"preparing",lastSeen:now}},Messages:[]partyMessage{},Revision:1,Epoch:1,MediaRevision:1,Position:in.Position,Speed:in.Speed,WantPlay:in.Playing,Waiting:true,createdAt:now,barrierAt:now,changed:make(chan struct{})}
 if in.Permissions!=nil{r.Permissions=*in.Permissions}
 h.rooms[id]=r;h.codes[code]=id;h.users[uid]=id
 return r,""
}
func(h *partyHub) join(uid int64,nick string,r *partyRoom,now time.Time)string{
 if r==nil{return "Комната не найдена"}
 if h.users[uid]!=""{return "Сначала выйдите из текущей комнаты"}
 if len(r.Members)>=partyMaxMembers{return "Комната заполнена"}
 p:=r.position(now);r.Members=append(r.Members,&partyMember{ID:uid,Nickname:nick,lastSeen:now,Status:"preparing"})
 h.users[uid]=r.ID;r.joined=true;r.barrier(now,p);return ""
}
func(h *partyHub) action(r *partyRoom,m *partyMember,in partyRequest,now time.Time)string{
 admin:=m.Admin
 allowed:=func(all bool)bool{return admin||all}
 switch in.Op{
 case "leave": h.remove(r,m.ID,now);return ""
 case "settings":
  if !admin||in.Permissions==nil{return "Недостаточно прав"}
  r.Permissions=*in.Permissions;r.bump()
 case "admin":
  target:=r.member(in.UserID);if m.ID!=r.OwnerID||target==nil||target.ID==r.OwnerID{return "Только создатель назначает администраторов"}
  target.Admin=in.Admin;r.bump()
 case "kick":
  target:=r.member(in.UserID);if !admin||target==nil||target.ID==r.OwnerID||target.Admin&&m.ID!=r.OwnerID{return "Недостаточно прав"}
  h.remove(r,target.ID,now)
 case "chat":
  msg:=strings.TrimSpace(in.Text);if msg==""||len([]rune(msg))>1000{return "Сообщение должно содержать от 1 до 1000 символов"}
  r.Messages=append(r.Messages,partyMessage{ID:r.Revision+1,UserID:m.ID,Nickname:m.Nickname,Text:msg,At:now.UnixMilli()})
  if len(r.Messages)>100 {r.Messages=append([]partyMessage(nil),r.Messages[len(r.Messages)-100:]...)}
  r.bump()
 case "ready":
  if in.Epoch!=r.Epoch{return ""}
  if !partyFinite(in.Duration)||in.Duration<0||in.Duration>86400{return "Некорректная длительность"}
  if !partyFinite(in.Position)||in.Position<0||in.Position>86400{return "Некорректная позиция"}
  status:=in.Status
  switch status{case "preparing","installing","buffering","seeking","ready","error":default:return "Некорректное состояние"}
  if in.Ready&&status!="ready"{return "Некорректное состояние готовности"}
  if in.Ready {
   if in.Duration<=0{return "Не определена длительность видео"}
   if r.Duration==0&&m.ID==r.OwnerID{r.Duration=in.Duration;r.Position=math.Min(r.Position,math.Max(0,r.Duration-.25))}
   if r.Duration>0&&math.Abs(r.Duration-in.Duration)>2 {in.Ready=false;status="error"}
   if in.Ready&&r.Waiting&&in.ReadyPosition!=nil {
    target:=math.Min(r.Position,math.Max(0,in.Duration-.25))
    if !partyFinite(*in.ReadyPosition)||math.Abs(*in.ReadyPosition-target)>.5{in.Ready=false;status="seeking"}
   }
  }
  if !in.Ready&&!r.Waiting {
   position:=r.position(now)
   // Freeze at a recent buffering position if it is close to the room clock.
   if r.Playing&&partyFinite(in.Position)&&in.Position>=0&&in.Position<=position&&position-in.Position<=3{position=in.Position}
   r.barrier(now,position)
  }
  if m.Ready!=in.Ready||m.Status!=status||m.Duration!=in.Duration{m.Ready=in.Ready;m.Status=status;m.Duration=in.Duration;r.bump()}
  r.maybeStart(now)
 case "ended":
  if in.Epoch==r.Epoch&&r.Duration>0&&r.position(now)>=r.Duration-2 {r.Position=math.Max(0,r.Duration-.25);r.Playing=false;r.WantPlay=false;r.StartAt=0;r.bump()}
 case "play","seek","speed","media":
  if in.Epoch!=r.Epoch{return "Состояние комнаты изменилось, повторите действие"}
  p:=r.position(now)
  switch in.Op{
  case "play":
   if !allowed(r.Permissions.Play){return "Управление воспроизведением только у администраторов"}
   if r.WantPlay==in.Playing{return ""}
   r.WantPlay=in.Playing
   if !in.Playing {r.Position=p;r.Playing=false;r.StartAt=0;r.bump()} else if !r.Waiting {r.Position=p;r.Playing=true;r.StartAt=now.Add(time.Second).UnixMilli();r.bump()} else {r.bump();r.maybeStart(now)}
  case "seek":
   if !allowed(r.Permissions.Seek){return "Перемотка только у администраторов"}
   if !partyFinite(in.Position)||in.Position<0||in.Position>86400{return "Некорректная позиция"}
   p=in.Position;if r.Duration>0{p=math.Min(p,math.Max(0,r.Duration-.25))};r.barrier(now,p)
  case "speed":
   if !allowed(r.Permissions.Speed){return "Скорость меняют администраторы"}
   if !partyFinite(in.Speed)||in.Speed<.25||in.Speed>4{return "Некорректная скорость"}
   r.Position=p;r.Speed=in.Speed;if r.Playing&&now.UnixMilli()>=r.StartAt{r.StartAt=now.UnixMilli()};r.bump()
  case "media":
   if !allowed(r.Permissions.Media){return "Источник и озвучку меняют администраторы"}
   if !partyValidMedia(in.Media){return "Некорректные параметры видео"}
   if r.Media.SourceID!=in.Media.SourceID||r.Media.ReleaseID!=in.Media.ReleaseID||r.Media.EpisodeID!=in.Media.EpisodeID {p=0}
   r.Media=*in.Media;r.MediaRevision++;r.Duration=0
   for _,member:=range r.Members{member.Duration=0}
   r.barrier(now,p)
  }
 default:return "Неизвестная команда"
 }
 return ""
}
func(h *partyHub) snapshot(r *partyRoom,err string,received time.Time)[]byte{
 // Marshal under the lock so no slice or member can race with a mutation.
 b,_:=json.Marshal(partyResponse{Room:r,ServerTime:time.Now().UnixMilli(),ServerReceivedAt:received.UnixMilli(),Error:err});return b
}
func(s *Server) registerParty(mux *http.ServeMux){
 hub:=newPartyHub()
 mux.HandleFunc("POST /api/v1/party",func(w http.ResponseWriter,r *http.Request){s.partyRequest(hub,w,r)})
 mux.HandleFunc("GET /api/v1/party/ws/{id}",func(w http.ResponseWriter,r *http.Request){s.partyWebSocket(hub,w,r)})
}
func(s *Server) partyRequest(h *partyHub,w http.ResponseWriter,r *http.Request){
 received:=time.Now()
 p,err:=s.Auth.Authenticate(r.Context(),r.Header.Get("Authorization"))
 if err!=nil||p.User.ID<=0{syncJSON(w,401,map[string]string{"error":"Unauthorized"});return}
 uid:=p.User.ID
 if _,err=s.licensing().ReleaseAccess(r.Context(),uid,r.Header.Get("X-Device-Token"));err!=nil{syncJSON(w,403,map[string]string{"error":"Active device required"});return}
 var in partyRequest
 r.Body=http.MaxBytesReader(w,r.Body,32*1024);dec:=json.NewDecoder(r.Body);dec.DisallowUnknownFields()
 if dec.Decode(&in)!=nil||dec.Decode(new(any))!=io.EOF{syncJSON(w,400,map[string]string{"error":"Invalid request"});return}
 now:=time.Now();h.mu.Lock();h.prune(now)
 if !h.quota(uid,in.Op,now){h.mu.Unlock();syncJSON(w,429,map[string]string{"error":"Rate limit"});return}
 var room *partyRoom;var issue string
 if in.Op=="create"||in.Op=="join"{
  var nick string
  h.mu.Unlock()
  ctx,cancel:=context.WithTimeout(r.Context(),3*time.Second)
  e:=s.DB.QueryRowContext(ctx,"SELECT COALESCE(NULLIF(nickname,''),login) FROM users WHERE id=$1 AND deleted_at IS NULL",uid).Scan(&nick);cancel()
  h.mu.Lock();now=time.Now();h.prune(now)
  if e!=nil{issue="Профиль недоступен"}else if in.Op=="create"{room,issue=h.create(uid,nick,in,now)}else{
   room=h.rooms[h.codes[in.Code]]
   if room!=nil{
    ids,_:=json.Marshal(partyMemberIDs(room))
    var blocked bool
    ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second)
    e:=s.DB.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM user_blocks WHERE (user_id=$1 AND target_id IN (SELECT value::bigint FROM jsonb_array_elements_text($2::jsonb))) OR (target_id=$1 AND user_id IN (SELECT value::bigint FROM jsonb_array_elements_text($2::jsonb))))",uid,string(ids)).Scan(&blocked);cancel()
    if e!=nil||blocked{issue="Комната недоступна"}
   }
   if issue==""{issue=h.join(uid,nick,room,now)}
  }
  if issue!=""{room=nil}
 }else{
  room=h.rooms[h.users[uid]]
  if room==nil||room.ID!=in.RoomID{room=nil}else{
   m:=room.member(uid);m.lastSeen=now
   if m.socket!=nil&&in.Op!="leave" {issue="Используйте WebSocket комнаты"}else if in.Op=="poll"&&in.Since==room.Revision{
    ch:=room.changed;h.mu.Unlock()
    timer:=time.NewTimer(5*time.Second);select{case <-ch:case <-timer.C:case <-r.Context().Done():timer.Stop();return};timer.Stop()
    h.mu.Lock();h.prune(time.Now());room=h.rooms[h.users[uid]]
    if room==nil||room.ID!=in.RoomID{room=nil}else{room.member(uid).lastSeen=time.Now()}
   }else if in.Op!="poll"{issue=h.action(room,m,in,now);room=h.rooms[h.users[uid]]}
  }
 }
 data:=h.snapshot(room,issue,received);h.mu.Unlock()
 w.Header().Set("Content-Type","application/json");_,_=w.Write(data)
}

// Sorting is used by tests to check the membership independent of insertion order.
func partyMemberIDs(r *partyRoom)[]int64{out:=make([]int64,0,len(r.Members));for _,m:=range r.Members{out=append(out,m.ID)};sort.Slice(out,func(i,j int)bool{return out[i]<out[j]});return out}
