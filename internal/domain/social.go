package domain
import "time"
type SocialRole struct {
 Name string `json:"name"`
 Color string `json:"color" pattern:"^#[0-9a-fA-F]{6}$"`
}
type SocialProfile struct {
 ID int64 `json:"id" minimum:"1"`
 Login string `json:"login"`
 Nickname string `json:"nickname"`
 AboutMe string `json:"aboutMe"`
 AvatarURL string `json:"avatarURL"`
 BannerURL string `json:"bannerURL"`
 Note string `json:"note"`
 Relationship string `json:"relationship" enum:"self,none,incoming,outgoing,friend,blocked"`
 Status string `json:"status" enum:"online,idle,dnd,offline,invisible"`
 ActivityTitle string `json:"activityTitle"`
 Episode string `json:"episode"`
 ActivitySource string `json:"activitySource"`
 ActivityDub string `json:"activityDub"`
 ActivityPosterURL string `json:"activityPosterURL"`
 Roles []SocialRole `json:"roles"`
 ShareActivity bool `json:"shareActivity"`
 CreatedAt time.Time `json:"createdAt"`
 UpdatedAt time.Time `json:"updatedAt"`
}
type ProfileInput struct {
 Nickname string `json:"nickname" maxLength:"64"`
 AboutMe string `json:"aboutMe" maxLength:"1000"`
 Status string `json:"status" enum:"online,idle,dnd,invisible"`
 ShareActivity bool `json:"shareActivity"`
}
