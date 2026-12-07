package domain

import "time"

type PlanTerms struct {
 Description string `json:"description" maxLength:"2000"`
 DurationDays *int `json:"durationDays,omitempty" minimum:"1" maximum:"36500"`
 UpdatesDays *int `json:"updatesDays,omitempty" minimum:"1" maximum:"36500"`
 MaxDevices *int `json:"maxDevices,omitempty" minimum:"1" maximum:"100"`
 Features []string `json:"features" maxItems:"32" uniqueItems:"true"`
}
type PlanInput struct {
 Name string `json:"name" minLength:"1" maxLength:"64"`
 PlanTerms
 Enabled bool `json:"enabled"`
}
type LicensePlan struct {
 ID int64 `json:"id" minimum:"1"`
 PlanInput
 Timestamps
}
type LicenseTerms struct {
 ExpiresAt *time.Time `json:"expiresAt,omitempty"`
 UpdatesUntil *time.Time `json:"updatesUntil,omitempty"`
 MaxDevices *int `json:"maxDevices,omitempty" minimum:"1" maximum:"100"`
}
type License struct {
 ID int64 `json:"id" minimum:"1"`
 UserID int64 `json:"userId" minimum:"1"`
 Login string `json:"login"`
 PlanID int64 `json:"planId" minimum:"1"`
 PlanName string `json:"planName"`
 Status string `json:"status" enum:"active,suspended,revoked,expired"`
 LicenseTerms
 Features []string `json:"features"`
 ActiveDevices int `json:"activeDevices" minimum:"0"`
 Timestamps
}
type LicenseStatus struct {
 License License `json:"license"`
 Valid bool `json:"valid"`
}
type Activation struct {
 ID int64 `json:"id" minimum:"1"`
 LicenseID int64 `json:"licenseId" minimum:"1"`
 Label string `json:"label"`
 Platform string `json:"platform" enum:"windows,android,linux,macos"`
 PublicKey string `json:"publicKey" pattern:"^[a-f0-9]{64}$"`
 RevokedAt *time.Time `json:"revokedAt,omitempty"`
 LastSeenAt time.Time `json:"lastSeenAt"`
 Timestamps
}
type LicenseEvent struct {
 ID int64 `json:"id" minimum:"1"`
 LicenseID int64 `json:"licenseId" minimum:"1"`
 ActorID *int64 `json:"actorId,omitempty"`
 Action string `json:"action"`
 Detail string `json:"detail"`
 Timestamps
}
type Challenge struct {
 Challenge string `json:"challenge" minLength:"43" maxLength:"43"`
 ExpiresAt time.Time `json:"expiresAt"`
}
type DeviceGrant struct {
 Activation Activation `json:"activation"`
 DeviceToken string `json:"deviceToken" minLength:"43" maxLength:"43"`
 ExpiresAt time.Time `json:"expiresAt"`
 OfflineToken string `json:"offlineToken,omitempty"`
 OfflineExpiresAt *time.Time `json:"offlineExpiresAt,omitempty"`
}
type OfflineClaims struct {
 Version int `json:"v"`
 Audience string `json:"aud"`
 UserID int64 `json:"userId"`
 LicenseID int64 `json:"licenseId"`
 ActivationID int64 `json:"activationId"`
 PublicKey string `json:"publicKey"`
 Features []string `json:"features"`
 UpdatesUntil *time.Time `json:"updatesUntil,omitempty"`
 IssuedAt int64 `json:"iat"`
 ExpiresAt int64 `json:"exp"`
}
