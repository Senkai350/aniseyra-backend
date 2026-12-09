
package httpapi

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "net/http"
 "time"

 "github.com/gorilla/websocket"
)

const partyWSMaxRequest = 32*1024
const partyWSPing = 5*time.Second
const partyWSReadTimeout = 16*time.Second
const partyWSWriteTimeout = 5*time.Second

// One active transport per account/room. A replacement invalidates the old
// connection before it can process another command or mark the member offline.
type partySocket struct { superseded chan struct{} }
type partyWSRequest struct {
 ID uint64 `json:"id"`
 Request partyRequest `json:"request"`
}
type partyWSFrame struct {
 Type string `json:"type"`
 ID uint64 `json:"id,omitempty"`
 Response json.RawMessage `json:"response"`
}
type partyWSIncoming struct { request partyWSRequest; received time.Time }
var partyUpgrader=websocket.Upgrader{
 HandshakeTimeout:5*time.Second,
 ReadBufferSize:4096,WriteBufferSize:4096,
 // Native clients send no Origin. Do not allow arbitrary browser origins.
 CheckOrigin:func(r *http.Request)bool{return r.Header.Get("Origin")==""},
}

func(h *partyHub) socketRoom(uid int64,id string,peer *partySocket)*partyRoom{
 r:=h.rooms[h.users[uid]]
 if r==nil||r.ID!=id{return nil}
 m:=r.member(uid);if m==nil||m.socket!=peer{return nil}
 return r
}
func(h *partyHub) attachSocket(uid int64,id string,now time.Time)*partySocket{
 r:=h.rooms[h.users[uid]]
 if r==nil||r.ID!=id{return nil}
 m:=r.member(uid);if m==nil{return nil}
 if m.socket!=nil{close(m.socket.superseded)}
 peer:=&partySocket{superseded:make(chan struct{})}
 m.socket=peer;m.lastSeen=now
 return peer
}
func(h *partyHub) detachSocket(uid int64,id string,peer *partySocket,now time.Time){
 r:=h.socketRoom(uid,id,peer);if r==nil{return}
 m:=r.member(uid);m.socket=nil;m.lastSeen=now
 // Hold the room immediately, but retain membership for a short reconnect grace.
 if !r.Waiting{r.barrier(now,r.position(now))}
 if m.Ready||m.Status!="preparing"{m.Ready=false;m.Status="preparing";r.bump()}
}
func(h *partyHub) wsAction(uid int64,id string,peer *partySocket,in partyWSRequest,received time.Time)([]byte,bool){
 h.mu.Lock();defer h.mu.Unlock()
 now:=time.Now();h.prune(now)
 r:=h.socketRoom(uid,id,peer)
 if r==nil{return h.snapshot(nil,"",received),false}
 if !h.quota(uid,in.Request.Op,now){return h.snapshot(r,"Слишком много запросов",received),true}
 m:=r.member(uid);m.lastSeen=now
 var issue string
 if in.Request.RoomID!=id{issue="Некорректная комната"}else{
  switch in.Request.Op{
  case "clock": // timing sample; no state mutation
  case "create","join","poll":issue="Недопустимая команда WebSocket"
  default:issue=h.action(r,m,in.Request,now)
  }
 }
 r=h.socketRoom(uid,id,peer)
 return h.snapshot(r,issue,received),r!=nil
}
func(s *Server) partyWebSocket(h *partyHub,w http.ResponseWriter,r *http.Request){
 authorization,device:=r.Header.Get("Authorization"),r.Header.Get("X-Device-Token")
 p,err:=s.Auth.Authenticate(r.Context(),authorization)
 if err!=nil||p.User.ID<=0{syncJSON(w,401,map[string]string{"error":"Unauthorized"});return}
 uid,id:=p.User.ID,r.PathValue("id")
 if _,err=s.licensing().ReleaseAccess(r.Context(),uid,device);err!=nil{syncJSON(w,403,map[string]string{"error":"Active device required"});return}
 h.mu.Lock();h.prune(time.Now())
 room:=h.rooms[h.users[uid]]
 member:=room!=nil&&room.ID==id&&room.member(uid)!=nil
 allowed:=member&&h.quota(uid,"ws",time.Now())
 h.mu.Unlock()
 if !member{syncJSON(w,404,map[string]string{"error":"Room not found"});return}
 if !allowed{syncJSON(w,429,map[string]string{"error":"Rate limit"});return}
 conn,err:=partyUpgrader.Upgrade(w,r,nil);if err!=nil{return}
 defer conn.Close()
 h.mu.Lock();peer:=h.attachSocket(uid,id,time.Now());h.mu.Unlock()
 if peer==nil{return}
 defer func(){h.mu.Lock();h.detachSocket(uid,id,peer,time.Now());h.mu.Unlock()}()
 incoming:=make(chan partyWSIncoming,16)
 done:=make(chan struct{})
 stop:=make(chan struct{});defer close(stop)
 conn.SetReadLimit(partyWSMaxRequest)
 _=conn.SetReadDeadline(time.Now().Add(partyWSReadTimeout))
 conn.SetPongHandler(func(string)error{return conn.SetReadDeadline(time.Now().Add(partyWSReadTimeout))})
 // Gorilla permits one reader and one writer. All data writes below are in
 // the handler goroutine; its default ping handler only uses WriteControl.
 go func(){
  defer close(done)
  for{
   kind,data,e:=conn.ReadMessage();if e!=nil{return}
   if kind!=websocket.TextMessage{return}
   received:=time.Now()
   var request partyWSRequest
   decoder:=json.NewDecoder(bytes.NewReader(data));decoder.DisallowUnknownFields()
   if decoder.Decode(&request)!=nil||decoder.Decode(new(any))!=io.EOF||request.ID==0{return}
   select{case incoming<-partyWSIncoming{request,received}:case <-stop:return;case <-peer.superseded:return;default:return}
  }
 }()
 write:=func(kind string,id uint64,data []byte)bool{
  _=conn.SetWriteDeadline(time.Now().Add(partyWSWriteTimeout))
  return conn.WriteJSON(partyWSFrame{Type:kind,ID:id,Response:data})==nil
 }
 ticker:=time.NewTicker(partyWSPing);defer ticker.Stop()
 var revision uint64
 for{
  h.mu.Lock();h.prune(time.Now())
  room:=h.socketRoom(uid,id,peer)
  var changed <-chan struct{}
  var snapshot []byte
  if room==nil{snapshot=h.snapshot(nil,"",time.Now())}else{
   changed=room.changed
   if revision!=room.Revision{revision=room.Revision;snapshot=h.snapshot(room,"",time.Now())}
  }
  h.mu.Unlock()
  if snapshot!=nil&&!write("state",0,snapshot){return}
  if room==nil{return}
  select{
  case <-done:return
  case <-peer.superseded:return
  case <-r.Context().Done():return
  case <-changed:continue
  case item:=<-incoming:
   // A periodically revalidated socket can never change another account's room.
   data,active:=h.wsAction(uid,id,peer,item.request,item.received)
   if !write("reply",item.request.ID,data)||!active{return}
  case <-ticker.C:
   // Native grant refresh rotates the device token. Reconnect with the new
   // credentials rather than retaining authorization forever.
   ctx,cancel:=context.WithTimeout(r.Context(),3*time.Second)
   principal,e:=s.Auth.Authenticate(ctx,authorization)
   if e==nil&&principal.User.ID==uid{_,e=s.licensing().ReleaseAccess(ctx,uid,device)}
   cancel()
   if e!=nil||principal.User.ID!=uid{return}
   h.mu.Lock()
   current:=h.socketRoom(uid,id,peer)
   if current!=nil{current.member(uid).lastSeen=time.Now()}
   h.mu.Unlock()
   if current==nil{return}
   if conn.WriteControl(websocket.PingMessage,nil,time.Now().Add(partyWSWriteTimeout))!=nil{return}
  }
 }
}
