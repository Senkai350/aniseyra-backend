package httpapi

import (
 "context"
 "strings"

 "github.com/danielgtaylor/huma/v2"
)

type UserOption struct {
 ID int64 `json:"id" minimum:"1"`
 Login string `json:"login" minLength:"3" maxLength:"64"`
}
type UserOptionsInput struct {
 AuthInput
 Query string `query:"q" required:"false" maxLength:"64"`
 UserID int64 `query:"id" required:"false" minimum:"0"`
 Limit int `query:"limit" default:"30" minimum:"1" maximum:"50"`
}

// userOptions returns only the account identifiers needed by selection controls.
// License managers do not need the broader users.read permission for issuance.
func(s *Server) userOptions(ctx context.Context,in *UserOptionsInput)(*Response[[]UserOption],error){
 p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
 if !p.Has("users.read")&&!p.Has("licenses.manage"){return nil,huma.Error403Forbidden("Permission denied")}
 q:=strings.ToLower(strings.TrimSpace(in.Query))
 rows,err:=s.DB.QueryContext(ctx,`SELECT id,login FROM users
 WHERE deleted_at IS NULL AND ($1::bigint=0 OR id=$1)
 AND ($2::text='' OR strpos(login,$2)>0 OR id::text=$2)
 ORDER BY CASE WHEN login=$2 OR id::text=$2 THEN 0 WHEN strpos(login,$2)=1 THEN 1 ELSE 2 END,login,id
 LIMIT $3`,in.UserID,q,in.Limit)
 if err!=nil{return nil,fail(err)};defer rows.Close()
 list:=[]UserOption{}
 for rows.Next(){var item UserOption;if err=rows.Scan(&item.ID,&item.Login);err!=nil{return nil,fail(err)};list=append(list,item)}
 if err=rows.Err();err!=nil{return nil,fail(err)}
 return good(list)
}
