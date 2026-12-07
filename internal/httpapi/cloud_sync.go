package httpapi

import (
 "bytes"
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "regexp"
 "strconv"
 "strings"
 "time"
)

const syncMaxBytes = 8 * 1024 * 1024
const syncMaxEntries = 50000
var syncID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

type syncEntries map[string]json.RawMessage
type syncExchange struct {
 SchemaVersion int `json:"schemaVersion"`
 DeviceID string `json:"deviceId"`
 Platform string `json:"platform"`
 OperationID string `json:"operationId"`
 BaseRevision int64 `json:"baseRevision"`
 Changes syncEntries `json:"changes"`
}
type syncResult struct {
 SchemaVersion int `json:"schemaVersion"`
 Revision int64 `json:"revision"`
 Entries syncEntries `json:"entries"`
 Accepted bool `json:"accepted"`
}
type syncSnapshotInfo struct {
 Revision int64 `json:"revision"`
 CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) registerSync(mux *http.ServeMux) {
 mux.HandleFunc("GET /api/v1/sync/state", s.syncState)
 mux.HandleFunc("GET /api/v1/sync/pull", s.syncState)
 mux.HandleFunc("POST /api/v1/sync/push", s.syncPush)
 mux.HandleFunc("GET /api/v1/sync/snapshots", s.syncListSnapshots)
 mux.HandleFunc("POST /api/v1/sync/snapshots/{revision}/restore", s.syncRestore)
 mux.HandleFunc("GET /api/v1/sync/devices", s.syncListDevices)
}
func syncJSON(w http.ResponseWriter, status int, v any) {
 w.Header().Set("Content-Type", "application/json")
 w.WriteHeader(status)
 _ = json.NewEncoder(w).Encode(v)
}
func (s *Server) syncUser(w http.ResponseWriter,r *http.Request) (int64,bool) {
 p,err:=s.Auth.Authenticate(r.Context(),r.Header.Get("Authorization"))
 if err!=nil || p.User.ID<=0 {
  syncJSON(w,401,map[string]string{"error":"Unauthorized"})
  return 0,false
 }
 return p.User.ID,true
}
func syncError(w http.ResponseWriter,err error) {
 if errors.Is(err,sql.ErrNoRows) {syncJSON(w,404,map[string]string{"error":"Not found"});return}
 syncJSON(w,500,map[string]string{"error":"Sync storage failure"})
}
func syncRead(ctx context.Context, q interface{QueryRowContext(context.Context,string,...any)*sql.Row}, uid int64, locked bool)(syncResult,error){
 result:=syncResult{SchemaVersion:1,Entries:syncEntries{},Accepted:true}
 stmt:="SELECT revision,entries FROM sync_state WHERE user_id=$1"
 if locked {stmt+=" FOR UPDATE"}
 var raw []byte
 err:=q.QueryRowContext(ctx,stmt,uid).Scan(&result.Revision,&raw)
 if errors.Is(err,sql.ErrNoRows)&&!locked{return result,nil}
 if err!=nil{return result,err}
 err=json.Unmarshal(raw,&result.Entries)
 return result,err
}
func (s *Server) syncState(w http.ResponseWriter,r *http.Request){
 uid,ok:=s.syncUser(w,r);if !ok{return}
 result,err:=syncRead(r.Context(),s.DB,uid,false)
 if err!=nil{syncError(w,err);return}
 syncJSON(w,200,result)
}
// The identity is a JSON tuple rather than a delimiter-joined string. Validate
// kinds, row shape and key equality so a broken client cannot write another row.
func validSyncChange(key string, raw json.RawMessage) bool {
 if len(key)>2048 || len(raw)>65536{return false}
 var id []json.RawMessage
 if json.Unmarshal([]byte(key),&id)!=nil || len(id)<2{return false}
 var kind string
 if json.Unmarshal(id[0],&kind)!=nil{return false}
 shape:=map[string][2]int{"folder":{1,5},"item":{2,6},"progress":{3,13},"choice":{3,9},"watched":{2,6}}
 spec,ok:=shape[kind];if !ok||len(id)!=spec[0]+1{return false}
 for i,v:=range id[1:]{
  if kind=="watched"&&i==1{var n float64;if json.Unmarshal(v,&n)!=nil||bytes.Equal(v,[]byte("null"))||n<0{return false};continue}
  var st string;if json.Unmarshal(v,&st)!=nil||len(st)==0||len(st)>512{return false}
 }
 if bytes.Equal(raw,[]byte("null")){return true}
 var row []json.RawMessage
 if json.Unmarshal(raw,&row)!=nil||len(row)!=spec[1]{return false}
 for i:=0;i<spec[0];i++{
  var a,b any
  if json.Unmarshal(id[i+1],&a)!=nil||json.Unmarshal(row[i],&b)!=nil{return false}
  // Key components have been restricted to strings or numeric episode numbers.
  switch a.(type){case string,float64:default:return false};switch b.(type){case string,float64:default:return false};if a!=b{return false}
 }
 for _,v:=range row{
  var val any;if json.Unmarshal(v,&val)!=nil{return false}
  switch val.(type){case nil,string,float64:default:return false}
 }
 text:=func(i int, nullable bool)bool{
  if bytes.Equal(row[i],[]byte("null")){return nullable}
  var v string;return json.Unmarshal(row[i],&v)==nil&&len(v)<=8192
 }
 stamp:=func(i int,nullable bool)bool{
  if bytes.Equal(row[i],[]byte("null")){return nullable}
  var v string;if json.Unmarshal(row[i],&v)!=nil{return false};_,err:=time.Parse(time.RFC3339Nano,v);return err==nil
 }
 numeric:=func(i int,nullable bool,nonnegative bool)bool{
  if bytes.Equal(row[i],[]byte("null")){return nullable}
  var v float64;return json.Unmarshal(row[i],&v)==nil&&(!nonnegative||v>=0)
 }
 enum:=func(i int,nullable bool,values ...string)bool{
  if bytes.Equal(row[i],[]byte("null")){return nullable}
  var v string;if json.Unmarshal(row[i],&v)!=nil{return false};for _,allowed:=range values{if v==allowed{return true}};return false
 }
 switch kind{
 case "folder":
  var p int64
  return text(1,false)&&enum(2,true,"planned","watching","completed","dropped")&&!bytes.Equal(row[3],[]byte("null"))&&json.Unmarshal(row[3],&p)==nil&&stamp(4,false)
 case "item":return text(2,false)&&text(3,true)&&text(4,true)&&stamp(5,false)
 case "progress":return numeric(3,false,true)&&numeric(4,true,true)&&stamp(5,true)&&stamp(6,true)&&stamp(7,false)&&numeric(8,true,true)&&text(9,true)&&text(10,true)&&text(11,true)&&stamp(12,false)
 case "choice":return text(3,true)&&text(4,true)&&text(5,false)&&text(6,false)&&text(7,true)&&stamp(8,false)
 case "watched":return (string(row[2])=="0"||string(row[2])=="1")&&enum(3,false,"auto","manual")&&stamp(4,true)&&stamp(5,false)
 }
 return false
}
func syncEqual(a,b json.RawMessage) bool {
 var aa,bb bytes.Buffer
 return json.Compact(&aa,a)==nil&&json.Compact(&bb,b)==nil&&bytes.Equal(aa.Bytes(),bb.Bytes())
}
func applySyncChanges(state,changes syncEntries) bool {
 changed:=false
 for k,v:=range changes{
  if bytes.Equal(v,[]byte("null")){
   if _,ok:=state[k];ok{delete(state,k);changed=true}
  }else if old,ok:=state[k];!ok||!syncEqual(old,v){
   state[k]=v;changed=true
  }
 }
 return changed
}
func (s *Server) syncPush(w http.ResponseWriter,r *http.Request) {
 uid,ok:=s.syncUser(w,r);if !ok{return}
 r.Body=http.MaxBytesReader(w,r.Body,syncMaxBytes)
 dec:=json.NewDecoder(r.Body);dec.DisallowUnknownFields()
 var in syncExchange
 if dec.Decode(&in)!=nil||dec.Decode(new(any))!=io.EOF||in.SchemaVersion!=1||in.BaseRevision<0||!syncID.MatchString(in.DeviceID)||!syncID.MatchString(in.OperationID)||len(in.Platform)>32||in.Changes==nil||len(in.Changes)>syncMaxEntries{
  syncJSON(w,400,map[string]string{"error":"Invalid sync request"});return
 }
 for k,v:=range in.Changes{if !validSyncChange(k,v){syncJSON(w,400,map[string]string{"error":"Invalid sync entry"});return}}
 ctx:=r.Context()
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{syncError(w,err);return};defer tx.Rollback()
 if _,err=tx.ExecContext(ctx,"INSERT INTO sync_state(user_id) VALUES($1) ON CONFLICT DO NOTHING",uid);err!=nil{syncError(w,err);return}
 result,err:=syncRead(ctx,tx,uid,true);if err!=nil{syncError(w,err);return}
 var prior int64
 err=tx.QueryRowContext(ctx,"SELECT revision FROM sync_operations WHERE user_id=$1 AND device_id=$2 AND operation_id=$3",uid,in.DeviceID,in.OperationID).Scan(&prior)
 if err!=nil&&!errors.Is(err,sql.ErrNoRows){syncError(w,err);return}
 if err==nil {
  // A retried request never applies twice. Return current state for reconciliation.
  result.Accepted=true
  syncJSON(w,200,result);return
 }
 if result.Revision!=in.BaseRevision{
  result.Accepted=false;syncJSON(w,200,result);return
 }
 if _,err=tx.ExecContext(ctx,`INSERT INTO sync_devices(user_id,device_id,platform) VALUES($1,$2,$3)
 ON CONFLICT(user_id,device_id) DO UPDATE SET last_seen_at=now(),platform=excluded.platform`,uid,in.DeviceID,in.Platform);err!=nil{syncError(w,err);return}
 if applySyncChanges(result.Entries,in.Changes){
  raw,e:=json.Marshal(result.Entries);if e!=nil{syncError(w,e);return}
  if len(raw)>syncMaxBytes||len(result.Entries)>syncMaxEntries{syncJSON(w,413,map[string]string{"error":"Sync quota exceeded"});return}
  if err=syncSave(ctx,tx,uid,&result,raw);err!=nil{syncError(w,err);return}
 }
 if len(in.Changes)>0{
  if _,err=tx.ExecContext(ctx,"INSERT INTO sync_operations(user_id,device_id,operation_id,revision) VALUES($1,$2,$3,$4)",uid,in.DeviceID,in.OperationID,result.Revision);err!=nil{syncError(w,err);return}
  if _,err=tx.ExecContext(ctx,"DELETE FROM sync_operations WHERE user_id=$1 AND created_at<now()-interval '30 days'",uid);err!=nil{syncError(w,err);return}
 }
 if err=tx.Commit();err!=nil{syncError(w,err);return}
 // The client already knows baseline + accepted patch. Only stale requests,
 // duplicate retries and explicit reads need a full snapshot.
 result.Entries=nil
 syncJSON(w,200,result)
}
func syncSave(ctx context.Context,tx *sql.Tx,uid int64,result *syncResult,raw []byte)error{
 // Preserve previous version, then publish a new monotonic revision.
 if _,err:=tx.ExecContext(ctx,`INSERT INTO sync_snapshots(user_id,revision,entries)
 SELECT user_id,revision,entries FROM sync_state WHERE user_id=$1 ON CONFLICT DO NOTHING`,uid);err!=nil{return err}
 result.Revision++
 if _,err:=tx.ExecContext(ctx,"UPDATE sync_state SET revision=$2,entries=$3::jsonb,updated_at=now() WHERE user_id=$1",uid,result.Revision,string(raw));err!=nil{return err}
 // Keep the last 10 revisions plus one snapshot per UTC day for 30 days.
 _,err:=tx.ExecContext(ctx,`DELETE FROM sync_snapshots s WHERE s.user_id=$1 AND s.revision NOT IN (
 SELECT revision FROM (SELECT revision FROM sync_snapshots WHERE user_id=$1 ORDER BY revision DESC LIMIT 10) recent
 UNION SELECT revision FROM (SELECT DISTINCT ON ((created_at AT TIME ZONE 'UTC')::date) revision
 FROM sync_snapshots WHERE user_id=$1 AND created_at>=now()-interval '30 days'
 ORDER BY (created_at AT TIME ZONE 'UTC')::date,revision DESC) daily
 )`,uid)
 return err
}
func(s *Server) syncListSnapshots(w http.ResponseWriter,r *http.Request){
 uid,ok:=s.syncUser(w,r);if !ok{return}
 rows,err:=s.DB.QueryContext(r.Context(),"SELECT revision,created_at FROM sync_snapshots WHERE user_id=$1 ORDER BY revision DESC",uid)
 if err!=nil{syncError(w,err);return};defer rows.Close()
 list:=[]syncSnapshotInfo{}
 for rows.Next(){var item syncSnapshotInfo;if err=rows.Scan(&item.Revision,&item.CreatedAt);err!=nil{syncError(w,err);return};list=append(list,item)}
 if err=rows.Err();err!=nil{syncError(w,err);return};syncJSON(w,200,list)
}
func(s *Server) syncRestore(w http.ResponseWriter,r *http.Request){
 uid,ok:=s.syncUser(w,r);if !ok{return}
 revision,err:=strconv.ParseInt(r.PathValue("revision"),10,64);if err!=nil||revision<0{syncJSON(w,400,map[string]string{"error":"Invalid revision"});return}
 ctx:=r.Context();tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{syncError(w,err);return};defer tx.Rollback()
 result,err:=syncRead(ctx,tx,uid,true);if err!=nil{syncError(w,err);return}
 var raw []byte
 err=tx.QueryRowContext(ctx,"SELECT entries FROM sync_snapshots WHERE user_id=$1 AND revision=$2",uid,revision).Scan(&raw)
 if err!=nil{syncError(w,err);return}
 if err=json.Unmarshal(raw,&result.Entries);err!=nil{syncError(w,err);return}
 if err=syncSave(ctx,tx,uid,&result,raw);err!=nil{syncError(w,err);return}
 if err=tx.Commit();err!=nil{syncError(w,err);return};syncJSON(w,200,result)
}
func(s *Server) syncListDevices(w http.ResponseWriter,r *http.Request){
 uid,ok:=s.syncUser(w,r);if !ok{return}
 rows,err:=s.DB.QueryContext(r.Context(),"SELECT device_id,platform,last_seen_at FROM sync_devices WHERE user_id=$1 ORDER BY last_seen_at DESC LIMIT 100",uid)
 if err!=nil{syncError(w,err);return};defer rows.Close()
 type device struct{ID string `json:"id"`; Platform string `json:"platform"`; LastSeen time.Time `json:"lastSeenAt"`}
 list:=[]device{}
 for rows.Next(){var d device;if err=rows.Scan(&d.ID,&d.Platform,&d.LastSeen);err!=nil{syncError(w,err);return};d.Platform=strings.TrimSpace(d.Platform);list=append(list,d)}
 if err=rows.Err();err!=nil{syncError(w,err);return};syncJSON(w,200,list)
}
