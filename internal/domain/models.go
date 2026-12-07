package domain

import "time"

type Timestamps struct {
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type User struct {
	ID int64 `json:"id" minimum:"1"`
	Login string `json:"login" minLength:"3" maxLength:"64"`
	Roles []string `json:"roles"`
	Permissions []string `json:"permissions"`
	Timestamps
}
type Role struct {
	ID int64 `json:"id" minimum:"1"`
	Name string `json:"name" minLength:"1" maxLength:"64"`
	Permissions []string `json:"permissions"`
	Timestamps
}
type Permission struct {
	Name string `json:"name" minLength:"1"`
	Timestamps
}
type Credentials struct {
	Login string `json:"login" minLength:"3" maxLength:"64" pattern:"^[a-zA-Z0-9_.-]+$"`
	Password string `json:"password" minLength:"12" maxLength:"72" writeOnly:"true"`
}
type LoginResult struct {
	Token string `json:"token" minLength:"43" maxLength:"43"`
	ExpiresAt time.Time `json:"expiresAt"`
	User User `json:"user"`
}
type Release struct {
	ID int64 `json:"id" minimum:"1"`
	Version string `json:"version" minLength:"5" maxLength:"64"`
	PatchNotes string `json:"patchNotes"`
	Description string `json:"description"`
	Author string `json:"author" minLength:"1"`
	Status string `json:"status" enum:"draft,published"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	Builds []Build `json:"builds"`
	Timestamps
}
type ReleaseInput struct {
	Version string `json:"version" minLength:"5" maxLength:"64"`
	PatchNotes string `json:"patchNotes" maxLength:"50000"`
	Description string `json:"description" maxLength:"10000"`
}
type Build struct {
	ID int64 `json:"id" minimum:"1"`
	ReleaseID int64 `json:"releaseId" minimum:"1"`
	Platform string `json:"platform" enum:"windows,android,linux,macos"`
	Architecture string `json:"architecture" enum:"x64,arm64,x86,arm"`
	Kind string `json:"kind" enum:"apk,aab,exe,msi,zip,appimage,deb,dmg,tar.gz"`
	FileName string `json:"fileName" minLength:"1"`
	Size int64 `json:"size" minimum:"1"`
	SHA256 string `json:"sha256" pattern:"^[a-f0-9]{64}$"`
	Signature string `json:"signature,omitempty"`
	DownloadURL string `json:"downloadUrl" minLength:"1"`
	Timestamps
}
type License struct {
	ID int64 `json:"id" minimum:"1"`
	UserID int64 `json:"userId" minimum:"1"`
	Login string `json:"login"`
	ExternalID string `json:"externalId" minLength:"1"`
	PlanID string `json:"planId"`
	Enabled bool `json:"enabled"`
	Timestamps
}
type LicenseStatus struct {
	License License `json:"license"`
	Valid bool `json:"valid"`
	UpdatesUntil int64 `json:"updatesUntil,omitempty"`
}
type OK struct { OK bool `json:"ok"` }
