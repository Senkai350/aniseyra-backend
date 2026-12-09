
package httpapi
import("encoding/json";"testing";"time")

func TestPartySocketReplacementAndDisconnectBarrier(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"owner",partyRequest{Media:media,Speed:1,Playing:true},now);if e!=""{t.Fatal(e)}
 if e=h.join(2,"guest",r,now);e!=""{t.Fatal(e)}
 owner:=h.attachSocket(1,r.ID,now);guest:=h.attachSocket(2,r.ID,now)
 ready:=partyRequest{Op:"ready",RoomID:r.ID,Epoch:r.Epoch,Status:"ready",Ready:true,Duration:100}
 h.wsAction(1,r.ID,owner,partyWSRequest{ID:1,Request:ready},now)
 h.wsAction(2,r.ID,guest,partyWSRequest{ID:1,Request:ready},now)
 if r.Waiting||!r.Playing{t.Fatal("not started")}
 replacement:=h.attachSocket(2,r.ID,now)
 select{case <-guest.superseded:default:t.Fatal("old connection was not invalidated")}
 h.detachSocket(2,r.ID,guest,now)
 if r.Waiting{t.Fatal("old connection stopped new connection")}
 _,active:=h.wsAction(2,r.ID,guest,partyWSRequest{ID:2,Request:partyRequest{Op:"chat",RoomID:r.ID,Text:"stale"}},now)
 if active||len(r.Messages)!=0{t.Fatal("old connection mutated room")}
 data,active:=h.wsAction(2,r.ID,replacement,partyWSRequest{ID:3,Request:partyRequest{Op:"seek",RoomID:r.ID,Epoch:r.Epoch,Position:20}},now)
 var out partyResponse;if json.Unmarshal(data,&out)!=nil||!active||out.Error==""{t.Fatal("guest bypassed permissions")}
 h.detachSocket(2,r.ID,replacement,now.Add(time.Second))
 if !r.Waiting||r.Playing||r.member(2).Ready{t.Fatal("disconnect did not hold playback")}
 if h.attachSocket(2,r.ID,now.Add(2*time.Second))==nil{t.Fatal("lost membership during reconnect grace")}
}
