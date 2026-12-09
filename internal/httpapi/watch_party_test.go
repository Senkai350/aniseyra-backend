
package httpapi
import("testing";"time")
func TestPartyBarrierAndPermissions(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"owner",partyRequest{Media:media,Speed:1,Playing:true},now)
 if e!=""||len(r.Code)!=6{t.Fatal(e)}
 if e=h.join(2,"guest",r,now);e!=""{t.Fatal(e)}
 if e=h.action(r,r.member(2),partyRequest{Op:"seek",Epoch:r.Epoch,Position:12},now);e==""{t.Fatal("guest seek allowed")}
 ready:=partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Duration:1400,Status:"ready"}
 h.action(r,r.member(1),ready,now);if !r.Waiting||r.Playing{t.Fatal("started before all ready")}
 h.action(r,r.member(2),ready,now);if r.Waiting||!r.Playing||r.StartAt<=now.UnixMilli(){t.Fatal("failed to start")}
 old:=r.Epoch
 h.action(r,r.member(2),partyRequest{Op:"ready",Epoch:old,Status:"buffering",Duration:1400},now.Add(time.Second))
 if !r.Waiting||r.Playing||r.Epoch==old{t.Fatal("did not pause for buffering")}
 h.action(r,r.member(1),ready,now);if r.member(1).Ready{t.Fatal("stale ready accepted")}
 h.action(r,r.member(1),partyRequest{Op:"settings",Permissions:&partyPermissions{Seek:true}},now)
 if e=h.action(r,r.member(2),partyRequest{Op:"seek",Epoch:r.Epoch,Position:30},now);e!=""||r.Position!=30{t.Fatal("shared seek",e)}
 if e=h.join(3,"third",r,now);e!=""{t.Fatal(e)}
 h.action(r,r.member(1),partyRequest{Op:"admin",UserID:2,Admin:true},now);if !r.member(2).Admin{t.Fatal("admin assignment failed")}
 h.remove(r,1,now);if r.OwnerID==1||!r.member(r.OwnerID).Admin||len(partyMemberIDs(r))!=2{t.Fatal("ownership transfer failed")}
 h.remove(r,2,now);if h.rooms[r.ID]!=nil||h.users[3]!=""{t.Fatal("room not dissolved")}
}
func TestPartyDurationAndExpiry(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"a",partyRequest{Media:media,Speed:1},now);if e!=""{t.Fatal(e)}
 h.join(2,"b",r,now)
 h.action(r,r.member(1),partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Duration:100,Status:"ready"},now)
 h.action(r,r.member(2),partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Duration:120,Status:"ready"},now)
 if !r.Waiting||r.member(2).Ready||r.member(2).Status!="error"{t.Fatal("mismatched video accepted")}
 h.prune(now.Add(partyHeartbeat+time.Second));if len(h.rooms)!=0{t.Fatal("expired room retained")}
}

func TestPartyRejectsPrematureReadyAfterSeek(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"owner",partyRequest{Media:media,Speed:1,Playing:true},now);if e!=""{t.Fatal(e)}
 if e=h.join(2,"guest",r,now);e!=""{t.Fatal(e)}
 h.action(r,r.member(1),partyRequest{Op:"seek",Epoch:r.Epoch,Position:42},now)
 at:=42.0;wrong:=10.0
 ready:=partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Status:"ready",Duration:100,ReadyPosition:&at}
 h.action(r,r.member(1),ready,now)
 ready.ReadyPosition=&wrong;h.action(r,r.member(2),ready,now)
 if !r.Waiting||r.Playing||r.member(2).Ready{t.Fatal("premature readiness accepted")}
 ready.ReadyPosition=&at;h.action(r,r.member(2),ready,now)
 if r.Waiting||!r.Playing||r.StartAt!=now.Add(time.Second).UnixMilli(){t.Fatal("barrier did not release at common deadline")}
}
func TestPartyClampsInitialPositionToDuration(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"owner",partyRequest{Media:media,Speed:1,Position:300},now);if e!=""{t.Fatal(e)}
 at:=99.75
 h.action(r,r.member(1),partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Status:"ready",Duration:100,ReadyPosition:&at},now)
 if r.Position!=at||!r.member(1).Ready{t.Fatal("initial position beyond video duration",r.Position)}
}

func TestPartySpeedPreservesScheduledStart(t *testing.T){
 h:=newPartyHub();now:=time.Now()
 media:=&partyMedia{SourceID:"source",ReleaseID:"release",EpisodeID:"ep",PlayerID:"player",Protocol:"hls",DubID:"dub",DubName:"Dub",Modules:[]partyModule{{ID:"source",Version:"1"},{ID:"player",Version:"1"}}}
 r,e:=h.create(1,"owner",partyRequest{Media:media,Speed:1,Playing:true},now);if e!=""{t.Fatal(e)}
 h.join(2,"guest",r,now)
 ready:=partyRequest{Op:"ready",Epoch:r.Epoch,Ready:true,Status:"ready",Duration:100}
 h.action(r,r.member(1),ready,now);h.action(r,r.member(2),ready,now)
 start:=r.StartAt
 h.action(r,r.member(1),partyRequest{Op:"speed",Epoch:r.Epoch,Speed:1.5},now.Add(100*time.Millisecond))
 if r.StartAt!=start||r.position(now.Add(200*time.Millisecond))!=0||r.Speed!=1.5{t.Fatal("speed change advanced scheduled start")}
}
