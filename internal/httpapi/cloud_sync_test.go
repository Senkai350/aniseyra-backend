package httpapi
import ("encoding/json";"testing")
func TestSyncChangeValidation(t *testing.T){
 for _,c:=range []struct{k,v string;valid bool}{
  {`["folder","folder-watching"]`,`["folder-watching","Watching","watching",2,"2026-12-07T00:00:00Z"]`,true},
  {`["folder","a"]`,`["b","Watching",null,2,"x"]`,false},
  {`["folder","a"]`,`null`,true},
  {`["settings","secret"]`,`null`,false},
  {`["folder","a"]`,`[{},"Watching",null,2,"x"]`,false},
 }{if got:=validSyncChange(c.k,json.RawMessage(c.v));got!=c.valid{t.Errorf("%s: %v",c.k,got)}}
}
func TestSyncChangesPreserveIndependentEntries(t *testing.T){
 s:=syncEntries{"a":json.RawMessage(`[1, 2]`),"b":json.RawMessage(`[3]`)}
 if applySyncChanges(s,syncEntries{"a":json.RawMessage(`[1,2]`)}){t.Fatal("unchanged")}
 if !applySyncChanges(s,syncEntries{"a":json.RawMessage("null"),"c":json.RawMessage("[4]")}){t.Fatal("expected change")}
 if _,ok:=s["a"];ok||len(s)!=2||string(s["b"])!="[3]"{t.Fatal(s)}
}
