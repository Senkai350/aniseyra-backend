package httpapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/hex"
 "fmt"
 "io"
 "mime"
 "os"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/danielgtaylor/huma/v2"
 "golang.org/x/mod/semver"
)
type ReleaseListInput struct{ AuthInput; Page; All bool `query:"all" default:"false"` }
type CreateReleaseInput struct{ AuthInput; Body domain.ReleaseInput }
type UpdateReleaseInput struct{ IDInput; Body domain.ReleaseInput }
type UploadInput struct{
 IDInput
 Platform string `query:"platform" enum:"windows,android,linux,macos"`
 Architecture string `query:"architecture" enum:"x64,arm64,x86,arm"`
 Kind string `query:"kind" enum:"apk,aab,exe,msi,zip,appimage,deb,dmg,tar.gz"`
 FileName string `query:"fileName" minLength:"1" maxLength:"255" pattern:"^[A-Za-z0-9._-]+$"`
 Signature string `header:"X-Update-Signature" required:"false" maxLength:"8192"`
 RawBody []byte `contentType:"application/octet-stream"`
}
type UpdateInput struct{
 AuthInput
 Platform string `path:"platform" enum:"windows,android,linux,macos"`
 Architecture string `path:"architecture" enum:"x64,arm64,x86,arm"`
 Kind string `query:"kind" enum:"apk,aab,exe,msi,zip,appimage,deb,dmg,tar.gz"`
 CurrentVersion string `query:"currentVersion" default:"0.0.0" maxLength:"64"`
}
type UpdateResult struct{
 Available bool `json:"available"`
 Release *domain.Release `json:"release,omitempty"`
 Build *domain.Build `json:"build,omitempty"`
}
var versionPattern=regexp.MustCompile("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)([-+].+)?$")
func validVersion(v string)bool{return len(v)<=64&&versionPattern.MatchString(v)&&semver.IsValid("v"+v)}
const releaseSQL=`SELECT id,version,patch_notes,description,author,status,published_at,created_at,updated_at FROM releases`
const buildSQL=`SELECT id,release_id,platform,architecture,kind,file_name,size,sha256,signature,created_at,updated_at FROM release_builds`
func scanRelease(r rowScanner)(domain.Release,error){
 var v domain.Release;v.Builds=[]domain.Build{}
 err:=r.Scan(&v.ID,&v.Version,&v.PatchNotes,&v.Description,&v.Author,&v.Status,&v.PublishedAt,&v.CreatedAt,&v.UpdatedAt);return v,err
}
func scanBuild(r rowScanner)(domain.Build,error){
 var v domain.Build;err:=r.Scan(&v.ID,&v.ReleaseID,&v.Platform,&v.Architecture,&v.Kind,&v.FileName,&v.Size,&v.SHA256,&v.Signature,&v.CreatedAt,&v.UpdatedAt)
 v.DownloadURL=fmt.Sprintf("/api/v1/builds/%d/download",v.ID);return v,err
}
func(s *Server) builds(ctx context.Context,id int64)([]domain.Build,error){
 rows,err:=s.DB.QueryContext(ctx,buildSQL+" WHERE release_id=$1 ORDER BY id",id);if err!=nil{return nil,err};defer rows.Close()
 list:=[]domain.Build{};for rows.Next(){v,e:=scanBuild(rows);if e!=nil{return nil,e};list=append(list,v)};return list,rows.Err()
}
func(s *Server) release(ctx context.Context,id int64)(domain.Release,error){
 r,err:=scanRelease(s.DB.QueryRowContext(ctx,releaseSQL+" WHERE id=$1",id));if err!=nil{return r,err};r.Builds,err=s.builds(ctx,id);return r,err
}
func(s *Server) readAccess(ctx context.Context,header,deviceToken string)(bool,*time.Time,error){
 if p,err:=s.publisher(ctx,header);err==nil&&p.Has("releases.write"){return true,nil,nil}
 p,err:=s.principal(ctx,header);if err!=nil{return false,nil,err}
 cutoff,e:=s.licensing().ReleaseAccess(ctx,p.User.ID,deviceToken);return false,cutoff,fail(e)
}
func allowedUpdate(cutoff,published *time.Time)bool{return cutoff==nil||published!=nil&&!published.After(*cutoff)}
func(s *Server) registerReleases(api huma.API){
 huma.Register(api,op("GET","/releases","list-releases","Releases",true),func(ctx context.Context,in *ReleaseListInput)(*Response[[]domain.Release],error){
  publisher,cutoff,err:=s.readAccess(ctx,in.Authorization,in.DeviceToken);if err!=nil{return nil,err};if in.All&&!publisher{return nil,huma.Error403Forbidden("Permission denied")}
  rows,err:=s.DB.QueryContext(ctx,releaseSQL+" WHERE ($1 OR status='published') AND ($2::timestamptz IS NULL OR published_at<=$2) ORDER BY COALESCE(published_at,created_at) DESC,id DESC LIMIT $3 OFFSET $4",in.All,cutoff,in.Limit,in.Offset);if err!=nil{return nil,fail(err)}
  list:=[]domain.Release{};for rows.Next(){r,e:=scanRelease(rows);if e!=nil{rows.Close();return nil,fail(e)};list=append(list,r)};err=rows.Err();rows.Close();if err!=nil{return nil,fail(err)}
  for i:=range list{list[i].Builds,err=s.builds(ctx,list[i].ID);if err!=nil{return nil,fail(err)}};return good(list)
 })
 huma.Register(api,op("GET","/releases/{id}","get-release","Releases",true),func(ctx context.Context,in *IDInput)(*Response[domain.Release],error){
  admin,cutoff,err:=s.readAccess(ctx,in.Authorization,in.DeviceToken);if err!=nil{return nil,err};r,err:=s.release(ctx,in.ID);if err!=nil{return nil,fail(err)}
  if !admin&&(r.Status!="published"||!allowedUpdate(cutoff,r.PublishedAt)){return nil,fail(sql.ErrNoRows)};return good(r)
 })
 huma.Register(api,op("POST","/releases","create-release","Releases",true),func(ctx context.Context,in *CreateReleaseInput)(*Response[domain.Release],error){
  p,err:=s.publisher(ctx,in.Authorization);if err!=nil{return nil,err};if !validVersion(in.Body.Version){return nil,huma.Error400BadRequest("Version must be SemVer (e.g. 1.2.3)")}
  var authorID any=p.User.ID;author:=p.User.Login;if p.CI{authorID=nil;author="CI"}
  var id int64;err=s.DB.QueryRowContext(ctx,"INSERT INTO releases(version,patch_notes,description,author_id,author) VALUES($1,$2,$3,$4,$5) RETURNING id",in.Body.Version,in.Body.PatchNotes,in.Body.Description,authorID,author).Scan(&id);if err!=nil{return nil,fail(err)}
  r,err:=s.release(ctx,id);if err!=nil{return nil,fail(err)};return good(r)
 })
 huma.Register(api,op("PUT","/releases/{id}","edit-draft","Releases",true),func(ctx context.Context,in *UpdateReleaseInput)(*Response[domain.Release],error){
  if _,err:=s.publisher(ctx,in.Authorization);err!=nil{return nil,err};if !validVersion(in.Body.Version){return nil,huma.Error400BadRequest("Version must be SemVer")}
  res,err:=s.DB.ExecContext(ctx,"UPDATE releases SET version=$1,patch_notes=$2,description=$3 WHERE id=$4 AND status='draft'",in.Body.Version,in.Body.PatchNotes,in.Body.Description,in.ID);if err!=nil{return nil,fail(err)};n,_:=res.RowsAffected();if n==0{return nil,huma.Error409Conflict("Only drafts can be edited")}
  r,err:=s.release(ctx,in.ID);if err!=nil{return nil,fail(err)};return good(r)
 })
 upload:=op("POST","/releases/{id}/builds","upload-build","Releases",true);upload.MaxBodyBytes=256*1024*1024;upload.BodyReadTimeout=10*time.Minute
 huma.Register(api,upload,s.upload)
 huma.Register(api,op("POST","/releases/{id}/publish","publish-release","Releases",true),func(ctx context.Context,in *IDInput)(*Response[domain.Release],error){
  if _,err:=s.publisher(ctx,in.Authorization);err!=nil{return nil,err};tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  var status string;if err=tx.QueryRowContext(ctx,"SELECT status FROM releases WHERE id=$1 FOR UPDATE",in.ID).Scan(&status);err!=nil{return nil,fail(err)}
  var count int;if err=tx.QueryRowContext(ctx,"SELECT count(*) FROM release_builds WHERE release_id=$1",in.ID).Scan(&count);err!=nil{return nil,fail(err)};if count==0{return nil,huma.Error409Conflict("Upload at least one build before publishing")}
  if status=="draft"{if _,err=tx.ExecContext(ctx,"UPDATE releases SET status='published',published_at=now() WHERE id=$1",in.ID);err!=nil{return nil,fail(err)}}
  if err=tx.Commit();err!=nil{return nil,fail(err)};r,err:=s.release(ctx,in.ID);if err!=nil{return nil,fail(err)};return good(r)
 })
 huma.Register(api,op("DELETE","/builds/{id}","delete-draft-build","Releases",true),func(ctx context.Context,in *IDInput)(*Response[domain.OK],error){
  if _,err:=s.publisher(ctx,in.Authorization);err!=nil{return nil,err};tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  var status,key string;if err=tx.QueryRowContext(ctx,"SELECT r.status,b.storage_key FROM release_builds b JOIN releases r ON r.id=b.release_id WHERE b.id=$1 FOR UPDATE OF r",in.ID).Scan(&status,&key);err!=nil{return nil,fail(err)}
  if status!="draft"{return nil,huma.Error409Conflict("Published builds are immutable")};res,err:=tx.ExecContext(ctx,"DELETE FROM release_builds WHERE id=$1",in.ID);if err!=nil{return nil,fail(err)};n,_:=res.RowsAffected();if n==0{return nil,fail(sql.ErrNoRows)}
  if err=tx.Commit();err!=nil{return nil,fail(err)};_ = os.Remove(filepath.Join(s.StorageDir,key));return good(domain.OK{OK:true})
 })
 huma.Register(api,op("DELETE","/releases/{id}","delete-draft-release","Releases",true),func(ctx context.Context,in *IDInput)(*Response[domain.OK],error){
  if _,err:=s.publisher(ctx,in.Authorization);err!=nil{return nil,err}
  tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
  var status string;if err=tx.QueryRowContext(ctx,"SELECT status FROM releases WHERE id=$1 FOR UPDATE",in.ID).Scan(&status);err!=nil{return nil,fail(err)}
  var count int;if err=tx.QueryRowContext(ctx,"SELECT count(*) FROM release_builds WHERE release_id=$1",in.ID).Scan(&count);err!=nil{return nil,fail(err)}
  if status!="draft"||count!=0{return nil,huma.Error409Conflict("Only empty draft releases can be deleted")}
  if _,err=tx.ExecContext(ctx,"DELETE FROM releases WHERE id=$1",in.ID);err!=nil{return nil,fail(err)};if err=tx.Commit();err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})
 })
 download:=op("GET","/builds/{id}/download","download-build","Releases",true);download.Responses=map[string]*huma.Response{"200":{Description:"Binary release file",Content:map[string]*huma.MediaType{"application/octet-stream":{Schema:&huma.Schema{Type:"string",Format:"binary"}}}}}
 huma.Register(api,download,s.download)
 huma.Register(api,op("GET","/updates/{platform}/{architecture}","check-update","Releases",true),s.update)
}
func validKind(platform,kind string)bool{
 allowed:=map[string]string{"windows":" exe msi zip ","android":" apk aab ","linux":" appimage deb tar.gz zip ","macos":" dmg zip tar.gz "}
 return strings.Contains(allowed[platform]," "+kind+" ")
}
func(s *Server) upload(ctx context.Context,in *UploadInput)(*Response[domain.Build],error){
 if _,err:=s.publisher(ctx,in.Authorization);err!=nil{return nil,err}
 if len(in.RawBody)==0||!validKind(in.Platform,in.Kind)||!strings.HasSuffix(strings.ToLower(in.FileName),"."+in.Kind){return nil,huma.Error400BadRequest("Invalid file or platform/format combination")}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
 var status string;if err=tx.QueryRowContext(ctx,"SELECT status FROM releases WHERE id=$1 FOR UPDATE",in.ID).Scan(&status);err!=nil{return nil,fail(err)};if status!="draft"{return nil,huma.Error409Conflict("Only drafts accept builds")}
 key,err:=auth.RandomToken();if err!=nil{return nil,fail(err)}
 path:=filepath.Join(s.StorageDir,key);file,err:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if err!=nil{return nil,fail(err)}
 committed:=false;defer func(){if !committed{_ = os.Remove(path)}}()
 _,err=file.Write(in.RawBody);if err==nil{err=file.Sync()};closeErr:=file.Close();if err==nil{err=closeErr};if err!=nil{return nil,fail(err)}
 hash:=sha256.Sum256(in.RawBody);var id int64
 err=tx.QueryRowContext(ctx,"INSERT INTO release_builds(release_id,platform,architecture,kind,file_name,storage_key,size,sha256,signature) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id",in.ID,in.Platform,in.Architecture,in.Kind,in.FileName,key,len(in.RawBody),hex.EncodeToString(hash[:]),in.Signature).Scan(&id);if err!=nil{return nil,fail(err)}
 b,err:=scanBuild(tx.QueryRowContext(ctx,buildSQL+" WHERE id=$1",id));if err!=nil{return nil,fail(err)}
 if err=tx.Commit();err!=nil{return nil,fail(err)};committed=true;return good(b)
}
func(s *Server) download(ctx context.Context,in *IDInput)(*huma.StreamResponse,error){
 admin,cutoff,err:=s.readAccess(ctx,in.Authorization,in.DeviceToken);if err!=nil{return nil,err}
 var key,name,status string;var size int64;var published *time.Time
 err=s.DB.QueryRowContext(ctx,"SELECT b.storage_key,b.file_name,b.size,r.status,r.published_at FROM release_builds b JOIN releases r ON r.id=b.release_id WHERE b.id=$1",in.ID).Scan(&key,&name,&size,&status,&published);if err!=nil{return nil,fail(err)}
 if !admin&&(status!="published"||!allowedUpdate(cutoff,published)){return nil,fail(sql.ErrNoRows)}
 file,err:=os.Open(filepath.Join(s.StorageDir,key));if err!=nil{return nil,fail(err)}
 info,err:=file.Stat();if err!=nil||!info.Mode().IsRegular()||info.Size()!=size{file.Close();return nil,huma.Error500InternalServerError("Artifact missing or corrupt")}
 return &huma.StreamResponse{Body:func(c huma.Context){defer file.Close();c.SetHeader("Content-Type","application/octet-stream");c.SetHeader("Content-Disposition",mime.FormatMediaType("attachment",map[string]string{"filename":name}));c.SetHeader("Content-Length",strconv.FormatInt(size,10));_,_=io.Copy(c.BodyWriter(),file)}},nil
}
func(s *Server) update(ctx context.Context,in *UpdateInput)(*Response[UpdateResult],error){
 if !validVersion(in.CurrentVersion)||!validKind(in.Platform,in.Kind){return nil,huma.Error400BadRequest("Invalid version or platform/format")}
 _,cutoff,err:=s.readAccess(ctx,in.Authorization,in.DeviceToken);if err!=nil{return nil,err}
 rows,err:=s.DB.QueryContext(ctx,"SELECT r.id,r.version,b.id FROM releases r JOIN release_builds b ON b.release_id=r.id WHERE r.status='published' AND ($1::timestamptz IS NULL OR r.published_at<=$1) AND b.platform=$2 AND b.architecture=$3 AND b.kind=$4",cutoff,in.Platform,in.Architecture,in.Kind);if err!=nil{return nil,fail(err)}
 var releaseID,buildID int64;best:="v"+in.CurrentVersion
 for rows.Next(){var id,bid int64;var version string;if err=rows.Scan(&id,&version,&bid);err!=nil{rows.Close();return nil,fail(err)}
  v:="v"+version;if semver.Prerelease(v)!=""&&semver.Prerelease("v"+in.CurrentVersion)==""{continue};if semver.Compare(v,best)>0{best=v;releaseID=id;buildID=bid}
 };err=rows.Err();rows.Close();if err!=nil{return nil,fail(err)};if releaseID==0{return good(UpdateResult{Available:false})}
 r,err:=s.release(ctx,releaseID);if err!=nil{return nil,fail(err)};for _,b:=range r.Builds{if b.ID==buildID{return good(UpdateResult{Available:true,Release:&r,Build:&b})}}
 return nil,huma.Error500InternalServerError("Artifact missing")
}
