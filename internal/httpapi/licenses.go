package httpapi

import (
 "context"

 "github.com/Senkai350/aniseyra-backend/internal/domain"
 "github.com/Senkai350/aniseyra-backend/internal/licensing"
 "github.com/danielgtaylor/huma/v2"
)
type LicenseListInput struct{ AuthInput; Page; UserID int64 `query:"userId" required:"false" minimum:"0"` }
type IssueLicenseInput struct{ IDInput; Body struct{ PlanID int64 `json:"planId" minimum:"1"` } }
type LicenseActionInput struct{ IDInput; Body struct{ Action string `json:"action" enum:"suspend,reinstate,revoke"` } }
type PlanCreateInput struct{ AuthInput; Body domain.PlanInput }
type PlanUpdateInput struct{ IDInput; Body domain.PlanInput }
type LicenseTermsInput struct{ IDInput; Body domain.LicenseTerms }
type DeviceInput struct{ IDInput; DeviceID int64 `path:"deviceId" minimum:"1"` }
type LicenseEventsInput struct{ IDInput; Page }
type ActivateInput struct{
 IDInput
 Body struct{
  PublicKey string `json:"publicKey" pattern:"^[a-fA-F0-9]{64}$"`
  Signature string `json:"signature" pattern:"^[a-fA-F0-9]{128}$"`
  Challenge string `json:"challenge" pattern:"^[A-Za-z0-9_-]{43}$"`
  Label string `json:"label" minLength:"1" maxLength:"128"`
  Platform string `json:"platform" enum:"windows,android,linux,macos"`
 }
}
type SigningKeyResult struct{ Algorithm string `json:"algorithm" enum:"Ed25519"`; PublicKey string `json:"publicKey" pattern:"^[a-f0-9]{64}$"` }
func(s *Server) licensing() licensing.Service { return licensing.Service{DB:s.DB,Signer:s.Signer} }

func(s *Server) registerLicenses(api huma.API){
 svc:=s.licensing()
 huma.Register(api,op("GET","/license-plans","list-license-plans","Licensing",true),func(ctx context.Context,in *AuthInput)(*Response[[]domain.LicensePlan],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  list,err:=svc.Plans(ctx);if err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("POST","/license-plans","create-license-plan","Licensing",true),func(ctx context.Context,in *PlanCreateInput)(*Response[domain.LicensePlan],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  plan,err:=svc.SavePlan(ctx,0,in.Body);if err!=nil{return nil,fail(err)};return good(plan)
 })
 huma.Register(api,op("PUT","/license-plans/{id}","edit-license-plan","Licensing",true),func(ctx context.Context,in *PlanUpdateInput)(*Response[domain.LicensePlan],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  plan,err:=svc.SavePlan(ctx,in.ID,in.Body);if err!=nil{return nil,fail(err)};return good(plan)
 })
 huma.Register(api,op("GET","/licenses","list-licenses","Licensing",true),func(ctx context.Context,in *LicenseListInput)(*Response[[]domain.License],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  list,err:=svc.List(ctx,in.UserID,in.Limit,in.Offset);if err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("GET","/licenses/me","my-licenses","Licensing",true),func(ctx context.Context,in *UsersInput)(*Response[[]domain.LicenseStatus],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
  list,err:=svc.List(ctx,p.User.ID,in.Limit,in.Offset);if err!=nil{return nil,fail(err)}
  result:=[]domain.LicenseStatus{};for _,l:=range list{result=append(result,domain.LicenseStatus{License:l,Valid:l.Status=="active"})};return good(result)
 })
 huma.Register(api,op("POST","/users/{id}/licenses","issue-license-to-user","Licensing",true),func(ctx context.Context,in *IssueLicenseInput)(*Response[domain.License],error){
  p,err:=s.require(ctx,in.Authorization,"licenses.manage");if err!=nil{return nil,err}
  l,err:=svc.Issue(ctx,in.ID,in.Body.PlanID,p.User.ID);if err!=nil{return nil,fail(err)};return good(l)
 })
 huma.Register(api,op("POST","/licenses/{id}/action","change-license-status","Licensing",true),func(ctx context.Context,in *LicenseActionInput)(*Response[domain.License],error){
  p,err:=s.require(ctx,in.Authorization,"licenses.manage");if err!=nil{return nil,err}
  l,err:=svc.ChangeStatus(ctx,in.ID,p.User.ID,in.Body.Action);if err!=nil{return nil,fail(err)};return good(l)
 })
 huma.Register(api,op("PUT","/licenses/{id}/terms","update-license-terms","Licensing",true),func(ctx context.Context,in *LicenseTermsInput)(*Response[domain.License],error){
  p,err:=s.require(ctx,in.Authorization,"licenses.manage");if err!=nil{return nil,err}
  l,err:=svc.UpdateTerms(ctx,in.ID,p.User.ID,in.Body);if err!=nil{return nil,fail(err)};return good(l)
 })
 huma.Register(api,op("POST","/licenses/{id}/challenge","request-device-challenge","Licensing",true),func(ctx context.Context,in *IDInput)(*Response[domain.Challenge],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
  ch,err:=svc.Challenge(ctx,p.User.ID,in.ID);if err!=nil{return nil,fail(err)};return good(ch)
 })
 huma.Register(api,op("POST","/licenses/{id}/activate","activate-or-refresh-device","Licensing",true),func(ctx context.Context,in *ActivateInput)(*Response[domain.DeviceGrant],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
  proof:=licensing.DeviceProof{PublicKey:in.Body.PublicKey,Signature:in.Body.Signature,Challenge:in.Body.Challenge,Label:in.Body.Label,Platform:in.Body.Platform}
  grant,err:=svc.Activate(ctx,p.User.ID,in.ID,proof);if err!=nil{return nil,fail(err)};return good(grant)
 })
 huma.Register(api,op("GET","/licenses/{id}/devices","list-license-devices","Licensing",true),func(ctx context.Context,in *IDInput)(*Response[[]domain.Activation],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
  list,err:=svc.Devices(ctx,in.ID,p.User.ID,p.Has("licenses.manage"));if err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("DELETE","/licenses/{id}/devices/{deviceId}","revoke-license-device","Licensing",true),func(ctx context.Context,in *DeviceInput)(*Response[domain.OK],error){
  p,err:=s.principal(ctx,in.Authorization);if err!=nil{return nil,err}
  if err=svc.RevokeDevice(ctx,in.ID,in.DeviceID,p.User.ID,p.Has("licenses.manage"));err!=nil{return nil,fail(err)};return good(domain.OK{OK:true})
 })
 huma.Register(api,op("GET","/licenses/{id}/events","list-license-events","Licensing",true),func(ctx context.Context,in *LicenseEventsInput)(*Response[[]domain.LicenseEvent],error){
  if _,err:=s.require(ctx,in.Authorization,"licenses.manage");err!=nil{return nil,err}
  list,err:=svc.Events(ctx,in.ID,in.Limit,in.Offset);if err!=nil{return nil,fail(err)};return good(list)
 })
 huma.Register(api,op("GET","/licensing/public-key","offline-license-public-key","Licensing",false),func(ctx context.Context,in *struct{})(*Response[SigningKeyResult],error){
  key:=s.Signer.PublicKey();if key==""{return nil,huma.Error404NotFound("Offline signing not configured")};return good(SigningKeyResult{Algorithm:"Ed25519",PublicKey:key})
 })
}
