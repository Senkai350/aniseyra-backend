package licensing

import (
 "crypto/ed25519"
 "crypto/rand"
 "encoding/hex"
 "testing"
 "time"
)
func TestProof(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 challenge:="test-challenge"
 sig:=hex.EncodeToString(ed25519.Sign(priv,[]byte(challengePrefix+challenge)))
 if _,err=VerifyProof(hex.EncodeToString(pub),sig,challenge);err!=nil{t.Fatal(err)}
 if _,err=VerifyProof(hex.EncodeToString(pub),sig,challenge+"x");err==nil{t.Fatal("accepted replay on new challenge")}
}
func TestDeadline(t *testing.T){
 now:=time.Now();limit:=now.Add(time.Minute)
 if !deadline(now,OfflineTTL,&limit).Equal(limit){t.Fatal("grant extends license expiry")}
}
