package licensing

import (
 "crypto/ed25519"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/domain"
)

var ErrDenied=errors.New("license or device access denied")
var ErrConflict=errors.New("license operation conflicts with current state")
var ErrInvalid=errors.New("invalid licensing parameters")
const DeviceTTL=15*time.Minute
const ChallengeTTL=5*time.Minute
const OfflineTTL=24*time.Hour
const challengePrefix="AniSeyra device activation v1:"

type Signer struct{ private ed25519.PrivateKey }

// An empty seed disables offline grants. Online licensing remains available.
func NewSigner(seedHex string)(*Signer,error){
 if seedHex==""{return &Signer{},nil}
 seed,err:=hex.DecodeString(seedHex)
 if err!=nil||len(seed)!=ed25519.SeedSize{return nil,errors.New("LICENSE_SIGNING_SEED must be a 32-byte hexadecimal Ed25519 seed")}
 return &Signer{private:ed25519.NewKeyFromSeed(seed)},nil
}
func(s *Signer) PublicKey()string{
 if s==nil||len(s.private)!=ed25519.PrivateKeySize{return ""}
 return hex.EncodeToString(s.private.Public().(ed25519.PublicKey))
}
func(s *Signer) Sign(claims domain.OfflineClaims)(string,error){
 if s.PublicKey()==""{return "",nil}
 raw,err:=json.Marshal(claims);if err!=nil{return "",err}
 payload:=base64.RawURLEncoding.EncodeToString(raw)
 return payload+"."+base64.RawURLEncoding.EncodeToString(ed25519.Sign(s.private,[]byte(payload))),nil
}
func VerifyProof(publicKeyHex,signatureHex,challenge string)([]byte,error){
 key,err:=hex.DecodeString(publicKeyHex);if err!=nil||len(key)!=ed25519.PublicKeySize{return nil,ErrInvalid}
 signature,err:=hex.DecodeString(signatureHex);if err!=nil||len(signature)!=ed25519.SignatureSize{return nil,ErrInvalid}
 if !ed25519.Verify(ed25519.PublicKey(key),[]byte(challengePrefix+challenge),signature){return nil,ErrDenied}
 return key,nil
}
func deadline(now time.Time,ttl time.Duration,expires *time.Time)time.Time{
 end:=now.Add(ttl);if expires!=nil&&expires.Before(end){return *expires};return end
}
