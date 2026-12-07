package keygate

import (
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "testing"
 "time"
)
func TestSignedLicenseAndEncryption(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 encryptionKey:=make([]byte,32);if _,err=rand.Read(encryptionKey);err!=nil{t.Fatal(err)}
 c,err:=New("https://example.invalid","test","product",hex.EncodeToString(pub),hex.EncodeToString(encryptionKey));if err!=nil{t.Fatal(err)}
 claims:=Claims{LicenseID:"license",ProductID:"product",PlanID:"plan",Status:"active",Identifier:"account-a",Expires:time.Now().Add(time.Hour).Unix()}
 raw,_:=json.Marshal(claims);payload:=base64.RawURLEncoding.EncodeToString(raw)
 token:=payload+"."+base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv,[]byte(payload)))
 if _,err=c.parseToken(token,"account-a");err!=nil{t.Fatal(err)}
 if _,err=c.parseToken(token,"account-b");err==nil{t.Fatal("cross-account token accepted")}
 if _,err=c.parseToken(token+"x","account-a");err==nil{t.Fatal("tampered token accepted")}
 enc,err:=c.Encrypt("KG-example","account-a");if err!=nil{t.Fatal(err)}
 if _,err=c.Decrypt(enc,"account-b");err==nil{t.Fatal("cross-account decryption accepted")}
 key,err:=c.Decrypt(enc,"account-a");if err!=nil||key!="KG-example"{t.Fatal("round-trip failed")}
}
