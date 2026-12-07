package httpapi
import (
 "context"
 "database/sql"
 "strings"
 "encoding/json"
 "regexp"
 "fmt"
 "bytes"
 "image"
 "image/png"
 _ "image/jpeg"
 "encoding/base64"
 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/danielgtaylor/huma/v2"
)
type SocialSearch struct{AuthInput; Page; Query string `query:"q" required:"false" maxLength:"64"`}
type SocialList struct{AuthInput; Page; Kind string `query:"kind" default:"friends" enum:"friends,incoming,outgoing,blocked"`}
type EditProfile struct{AuthInput;Body domain.ProfileInput}
type RelationshipInput struct{IDInput;Body struct{Action string `json:"action" enum:"request,accept,remove,block,unblock"`}}
type NoteInput struct{IDInput;Body struct{Note string `json:"note" maxLength:"1000"`}}
type PresenceInput struct{AuthInput;Body struct{Title string `json:"title" maxLength:"256"`;Episode string `json:"episode" maxLength:"64"`;Source string `json:"source,omitempty" maxLength:"128"`;Dub string `json:"dub,omitempty" maxLength:"128"`;PosterKey string `json:"posterKey,omitempty" maxLength:"64"`;PosterData string `json:"posterData,omitempty" maxLength:"699052"`}}
type MediaInput struct{IDInput;Kind string `path:"kind" enum:"avatar,banner"`}
type MediaUpload struct{AuthInput;Kind string `path:"kind" enum:"avatar,banner"`;Body struct{Data string `json:"data" maxLength:"5592408"`}}
type MediaResult struct{Data string `json:"data"`}
const profileSQL=`SELECT u.id,u.login,COALESCE(NULLIF(u.nickname,''),u.login),CASE WHEN b.user_id IS NULL THEN u.about_me ELSE '' END,
 CASE WHEN b.user_id IS NULL AND EXISTS(SELECT 1 FROM user_media WHERE user_id=u.id AND kind='avatar') THEN '/api/v1/social/users/'||u.id||'/media/avatar' ELSE '' END,
 CASE WHEN b.user_id IS NULL AND EXISTS(SELECT 1 FROM user_media WHERE user_id=u.id AND kind='banner') THEN '/api/v1/social/users/'||u.id||'/media/banner' ELSE '' END,
 COALESCE(n.note,''),
 CASE WHEN u.id=$1 THEN 'self' WHEN b.user_id IS NOT NULL THEN 'blocked' WHEN r.accepted THEN 'friend' WHEN r.requester_id=$1 THEN 'outgoing' WHEN r.requester_id IS NOT NULL THEN 'incoming' ELSE 'none' END,
 CASE WHEN u.id=$1 THEN u.presence WHEN r.accepted AND b.user_id IS NULL AND u.presence<>'invisible' AND p.expires_at>now() THEN u.presence ELSE 'offline' END,
 CASE WHEN (u.id=$1 OR r.accepted) AND b.user_id IS NULL AND u.share_activity AND u.presence<>'invisible' AND p.expires_at>now() THEN p.activity_title ELSE '' END,
 CASE WHEN (u.id=$1 OR r.accepted) AND b.user_id IS NULL AND u.share_activity AND u.presence<>'invisible' AND p.expires_at>now() THEN p.episode ELSE '' END,
 CASE WHEN (u.id=$1 OR r.accepted) AND b.user_id IS NULL AND u.share_activity AND u.presence<>'invisible' AND p.expires_at>now() THEN p.activity_source ELSE '' END,
 CASE WHEN (u.id=$1 OR r.accepted) AND b.user_id IS NULL AND u.share_activity AND u.presence<>'invisible' AND p.expires_at>now() THEN p.activity_dub ELSE '' END,
 CASE WHEN (u.id=$1 OR r.accepted) AND b.user_id IS NULL AND u.share_activity AND u.presence<>'invisible' AND p.expires_at>now() AND p.activity_poster_data IS NOT NULL THEN '/api/v1/social/users/'||u.id||'/activity-poster?v='||p.activity_poster_url ELSE '' END,
 CASE WHEN b.user_id IS NULL THEN COALESCE((SELECT json_agg(json_build_object('name',rr.name,'color',rr.color) ORDER BY rr.name) FROM roles rr JOIN user_roles ur ON ur.role_id=rr.id WHERE ur.user_id=u.id),'[]'::json) ELSE '[]'::json END,
 CASE WHEN u.id=$1 THEN u.share_activity ELSE false END,u.created_at,u.updated_at
 FROM users u LEFT JOIN user_relationships r ON r.low_id=LEAST(u.id,$1) AND r.high_id=GREATEST(u.id,$1)
 LEFT JOIN user_blocks b ON b.user_id=$1 AND b.target_id=u.id
 LEFT JOIN user_notes n ON n.user_id=$1 AND n.target_id=u.id
 LEFT JOIN user_presence p ON p.user_id=u.id
 WHERE u.deleted_at IS NULL AND (b.user_id IS NOT NULL OR NOT EXISTS(SELECT 1 FROM user_blocks x WHERE x.user_id=u.id AND x.target_id=$1))`
func scanProfile(r rowScanner)(domain.SocialProfile,error){
 var p domain.SocialProfile;var roles []byte
 err:=r.Scan(&p.ID,&p.Login,&p.Nickname,&p.AboutMe,&p.AvatarURL,&p.BannerURL,&p.Note,&p.Relationship,&p.Status,&p.ActivityTitle,&p.Episode,&p.ActivitySource,&p.ActivityDub,&p.ActivityPosterURL,&roles,&p.ShareActivity,&p.CreatedAt,&p.UpdatedAt)
 if err==nil{err=json.Unmarshal(roles,&p.Roles)};return p,err
}
func(s *Server) profile(ctx context.Context,viewer,id int64)(*Response[domain.SocialProfile],error){
 p,err:=scanProfile(s.DB.QueryRowContext(ctx,profileSQL+" AND u.id=$2",viewer,id));if err!=nil{return nil,fail(err)};return good(p)
}
func(s *Server) socialList(ctx context.Context,viewer int64,where string,args ...any)(*Response[[]domain.SocialProfile],error){
 rows,err:=s.DB.QueryContext(ctx,profileSQL+where,append([]any{viewer},args...)...);if err!=nil{return nil,fail(err)};defer rows.Close()
 list:=[]domain.SocialProfile{};for rows.Next(){p,e:=scanProfile(rows);if e!=nil{return nil,fail(e)};list=append(list,p)};if err=rows.Err();err!=nil{return nil,fail(err)};return good(list)
}
func(s *Server) registerSocial(api huma.API){
 huma.Register(api,op("GET","/social/me","my-profile","Social",true),func(ctx context.Context,in *AuthInput)(*Response[domain.SocialProfile],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e};return s.profile(ctx,p.User.ID,p.User.ID)})
 huma.Register(api,op("GET","/social/users/{id}","social-profile","Social",true),func(ctx context.Context,in *IDInput)(*Response[domain.SocialProfile],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e};return s.profile(ctx,p.User.ID,in.ID)})
 huma.Register(api,op("GET","/social/search","search-accounts","Social",true),func(ctx context.Context,in *SocialSearch)(*Response[[]domain.SocialProfile],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e};q:=strings.ToLower(strings.TrimSpace(in.Query));if len([]rune(q))<2{return good([]domain.SocialProfile{})}
 return s.socialList(ctx,p.User.ID," AND u.id<>$1 AND b.user_id IS NULL AND (strpos(u.login,$2)>0 OR strpos(lower(u.nickname),$2)>0) ORDER BY u.login LIMIT $3 OFFSET $4",q,in.Limit,in.Offset)})
 huma.Register(api,op("GET","/social/relationships","list-relationships","Social",true),func(ctx context.Context,in *SocialList)(*Response[[]domain.SocialProfile],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
 cond:=map[string]string{"friends":"r.accepted AND b.user_id IS NULL","incoming":"NOT r.accepted AND r.requester_id<>$1 AND b.user_id IS NULL","outgoing":"NOT r.accepted AND r.requester_id=$1 AND b.user_id IS NULL","blocked":"b.user_id IS NOT NULL"}[in.Kind]
 return s.socialList(ctx,p.User.ID," AND u.id<>$1 AND ("+cond+") ORDER BY u.login LIMIT $2 OFFSET $3",in.Limit,in.Offset)})
 huma.Register(api,op("PUT","/social/me","edit-profile","Social",true),func(ctx context.Context,in *EditProfile)(*Response[domain.SocialProfile],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
 _,err:=s.DB.ExecContext(ctx,"UPDATE users SET nickname=$2,about_me=$3,presence=$4,share_activity=$5 WHERE id=$1 AND deleted_at IS NULL",p.User.ID,strings.TrimSpace(in.Body.Nickname),in.Body.AboutMe,in.Body.Status,in.Body.ShareActivity);if err!=nil{return nil,fail(err)}
 return s.profile(ctx,p.User.ID,p.User.ID)})
 huma.Register(api,op("POST","/social/users/{id}/relationship","change-relationship","Social",true),s.relationship)
 huma.Register(api,op("PUT","/social/users/{id}/note","save-private-note","Social",true),func(ctx context.Context,in *NoteInput)(*Response[domain.OK],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e};if p.User.ID==in.ID{return nil,huma.Error400BadRequest("Cannot note yourself")}
 res,err:=s.DB.ExecContext(ctx,`INSERT INTO user_notes(user_id,target_id,note) SELECT $1,id,$3 FROM users WHERE id=$2 AND deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM user_blocks WHERE user_id=$2 AND target_id=$1) ON CONFLICT(user_id,target_id) DO UPDATE SET note=excluded.note`,p.User.ID,in.ID,in.Body.Note)
 if err!=nil{return nil,fail(err)};n,_:=res.RowsAffected();if n==0{return nil,fail(sql.ErrNoRows)};return good(domain.OK{OK:true})})
 huma.Register(api,op("POST","/social/presence","heartbeat","Social",true),func(ctx context.Context,in *PresenceInput)(*Response[domain.OK],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
 title:=strings.TrimSpace(in.Body.Title);episode,source,dub,key:=in.Body.Episode,in.Body.Source,in.Body.Dub,in.Body.PosterKey
 if title==""{episode="";source="";dub="";key=""}
 if !posterKeyPattern.MatchString(key){key=""}
 var thumbnail []byte
 if key!=""&&in.Body.PosterData!=""{thumbnail=makeActivityThumbnail(in.Body.PosterData)}
 _,err:=s.DB.ExecContext(ctx,`INSERT INTO user_presence(user_id,activity_title,episode,activity_source,activity_dub,activity_poster_url,activity_poster_data,expires_at) SELECT id,CASE WHEN share_activity AND presence<>'invisible' THEN $2 ELSE '' END,CASE WHEN share_activity AND presence<>'invisible' THEN $3 ELSE '' END,CASE WHEN share_activity AND presence<>'invisible' THEN $4 ELSE '' END,CASE WHEN share_activity AND presence<>'invisible' THEN $5 ELSE '' END,CASE WHEN share_activity AND presence<>'invisible' THEN $6 ELSE '' END,CASE WHEN share_activity AND presence<>'invisible' THEN $7::bytea ELSE NULL END,now()+interval '90 seconds' FROM users WHERE id=$1 AND deleted_at IS NULL ON CONFLICT(user_id) DO UPDATE SET activity_title=excluded.activity_title,episode=excluded.episode,activity_source=excluded.activity_source,activity_dub=excluded.activity_dub,activity_poster_url=excluded.activity_poster_url,activity_poster_data=CASE WHEN excluded.activity_poster_url='' THEN NULL WHEN excluded.activity_poster_data IS NOT NULL THEN excluded.activity_poster_data WHEN user_presence.activity_poster_url=excluded.activity_poster_url THEN user_presence.activity_poster_data ELSE NULL END,expires_at=excluded.expires_at`,p.User.ID,title,episode,source,dub,key,thumbnail);if err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})})
 huma.Register(api,op("GET","/social/users/{id}/activity-poster","activity-poster","Social",true),func(ctx context.Context,in *IDInput)(*Response[MediaResult],error){
  p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
  var data []byte
  err:=s.DB.QueryRowContext(ctx,`SELECT a.activity_poster_data FROM user_presence a JOIN users u ON u.id=a.user_id WHERE a.user_id=$2 AND u.deleted_at IS NULL AND u.share_activity AND u.presence<>'invisible' AND a.expires_at>now() AND a.activity_title<>'' AND a.activity_poster_data IS NOT NULL AND ($1=$2 OR EXISTS(SELECT 1 FROM user_relationships r WHERE r.low_id=LEAST($1::bigint,$2::bigint) AND r.high_id=GREATEST($1,$2) AND r.accepted)) AND NOT EXISTS(SELECT 1 FROM user_blocks WHERE (user_id=$1 AND target_id=$2) OR (user_id=$2 AND target_id=$1))`,p.User.ID,in.ID).Scan(&data)
  if err!=nil{return nil,fail(err)};return good(MediaResult{Data:"data:image/png;base64,"+base64.StdEncoding.EncodeToString(data)})
 })
 upload:=op("PUT","/social/me/media/{kind}","upload-profile-media","Social",true);upload.MaxBodyBytes=6*1024*1024
 huma.Register(api,upload,s.uploadProfileMedia)
 huma.Register(api,op("GET","/social/users/{id}/media/{kind}","read-profile-media","Social",true),func(ctx context.Context,in *MediaInput)(*Response[MediaResult],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
 var data []byte;var mime string
 err:=s.DB.QueryRowContext(ctx,`SELECT m.data,m.mime FROM user_media m JOIN users u ON u.id=m.user_id WHERE m.user_id=$2 AND m.kind=$3 AND u.deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM user_blocks WHERE (user_id=$2 AND target_id=$1) OR (user_id=$1 AND target_id=$2))`,p.User.ID,in.ID,in.Kind).Scan(&data,&mime)
 if err!=nil{return nil,fail(err)};return good(MediaResult{Data:"data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(data)})})
}
func(s *Server) relationship(ctx context.Context,in *RelationshipInput)(*Response[domain.OK],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e};me,id:=p.User.ID,in.ID
 if me==id{return nil,huma.Error400BadRequest("Cannot target yourself")}
 tx,err:=s.DB.BeginTx(ctx,nil);if err!=nil{return nil,fail(err)};defer tx.Rollback()
 // Serialize changes to both directions of the same pair.
 if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(hashtextextended($1,0))",fmt.Sprintf("social:%d:%d",min(me,id),max(me,id)));err!=nil{return nil,fail(err)}
 var exists bool;if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND deleted_at IS NULL)",id).Scan(&exists);err!=nil{return nil,fail(err)};if !exists{return nil,fail(sql.ErrNoRows)}
 switch in.Body.Action{
 case "block":
  _,err=tx.ExecContext(ctx,"INSERT INTO user_blocks(user_id,target_id) VALUES($1,$2) ON CONFLICT DO NOTHING",me,id)
  if err==nil{_,err=tx.ExecContext(ctx,"DELETE FROM user_relationships WHERE low_id=LEAST($1::bigint,$2::bigint) AND high_id=GREATEST($1,$2)",me,id)}
 case "unblock":_,err=tx.ExecContext(ctx,"DELETE FROM user_blocks WHERE user_id=$1 AND target_id=$2",me,id)
 case "remove":_,err=tx.ExecContext(ctx,"DELETE FROM user_relationships WHERE low_id=LEAST($1::bigint,$2::bigint) AND high_id=GREATEST($1,$2)",me,id)
 case "request","accept":
  var blocked bool;err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM user_blocks WHERE (user_id=$1 AND target_id=$2) OR (user_id=$2 AND target_id=$1))",me,id).Scan(&blocked)
  if err!=nil{return nil,fail(err)};if blocked{return nil,fail(sql.ErrNoRows)}
  if in.Body.Action=="request"{_,err=tx.ExecContext(ctx,"INSERT INTO user_relationships(low_id,high_id,requester_id) VALUES(LEAST($1::bigint,$2::bigint),GREATEST($1,$2),$1) ON CONFLICT DO NOTHING",me,id)
  }else{var res sql.Result;res,err=tx.ExecContext(ctx,"UPDATE user_relationships SET accepted=true WHERE low_id=LEAST($1::bigint,$2::bigint) AND high_id=GREATEST($1,$2) AND requester_id=$2 AND NOT accepted",me,id);if err==nil{n,_:=res.RowsAffected();if n==0{return nil,huma.Error409Conflict("No incoming request")}}}
 }
 if err!=nil{return nil,fail(err)};if err=tx.Commit();err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})
}
func(s *Server) uploadProfileMedia(ctx context.Context,in *MediaUpload)(*Response[domain.OK],error){
 p,e:=s.principal(ctx,in.Authorization);if e!=nil{return nil,e}
 if in.Body.Data==""{_,err:=s.DB.ExecContext(ctx,"DELETE FROM user_media WHERE user_id=$1 AND kind=$2",p.User.ID,in.Kind);if err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})}
 raw,err:=base64.StdEncoding.DecodeString(in.Body.Data);if err!=nil||len(raw)>4*1024*1024{return nil,huma.Error400BadRequest("Invalid image")}
 cfg,_,err:=image.DecodeConfig(bytes.NewReader(raw));if err!=nil||cfg.Width<1||cfg.Height<1||cfg.Width>2048||cfg.Height>2048{return nil,huma.Error400BadRequest("PNG/JPEG max 2048x2048")}
 img,_,err:=image.Decode(bytes.NewReader(raw));if err!=nil{return nil,huma.Error400BadRequest("Invalid image")}
 var b bytes.Buffer;if err=png.Encode(&b,img);err!=nil||b.Len()>4*1024*1024{return nil,huma.Error400BadRequest("Encoded image exceeds 4 MiB")}
 _,err=s.DB.ExecContext(ctx,"INSERT INTO user_media(user_id,kind,data,mime) VALUES($1,$2,$3,'image/png') ON CONFLICT(user_id,kind) DO UPDATE SET data=excluded.data,mime=excluded.mime",p.User.ID,in.Kind,b.Bytes())
 if err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})
}

var posterKeyPattern=regexp.MustCompile("^[a-f0-9]{64}$")

// The server never fetches remote image URLs. Decode and center-crop a bounded
// PNG/JPEG upload to prevent third-party tracking requests from viewers.
func makeActivityThumbnail(data string)[]byte{
 raw,err:=base64.StdEncoding.DecodeString(data);if err!=nil||len(raw)>512*1024{return nil}
 cfg,_,err:=image.DecodeConfig(bytes.NewReader(raw));if err!=nil||cfg.Width<1||cfg.Height<1||cfg.Width>2048||cfg.Height>2048{return nil}
 src,_,err:=image.Decode(bytes.NewReader(raw));if err!=nil{return nil}
 b:=src.Bounds();side:=min(b.Dx(),b.Dy());if side<1{return nil}
 x0,y0:=b.Min.X+(b.Dx()-side)/2,b.Min.Y+(b.Dy()-side)/2
 dst:=image.NewRGBA(image.Rect(0,0,128,128))
 for y:=0;y<128;y++{for x:=0;x<128;x++{dst.Set(x,y,src.At(x0+x*side/128,y0+y*side/128))}}
 var out bytes.Buffer;if png.Encode(&out,dst)!=nil||out.Len()>131072{return nil};return out.Bytes()
}
