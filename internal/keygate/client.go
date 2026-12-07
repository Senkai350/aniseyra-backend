package keygate

import (
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "net/url"
 "regexp"
 "strings"
 "time"
)
var ErrDenied=errors.New("license denied")
var ErrUnavailable=errors.New("licensing unavailable")
var identifierPattern=regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")
type Client struct{ URL,APIKey,ProductID string; Key ed25519.PublicKey; HTTP *http.Client; seal cipher.AEAD }
type Claims struct {
 LicenseID string `json:"lid"`
 ProductID string `json:"pid"`
 PlanID string `json:"pln"`
 Status string `json:"sts"`
 Identifier string `json:"did"`
 Expires int64 `json:"exp"`
 UpdatesUntil int64 `json:"upd"`
}
func New(base,apiKey,product,publicKey,encryptionKey string)(*Client,error){
 if base==""&&apiKey==""&&product==""&&publicKey==""&&encryptionKey==""{return &Client{},nil}
 u,err:=url.Parse(base)
 if err!=nil||u.Host==""||(u.Scheme!="https"&&u.Scheme!="http")||u.User!=nil||u.RawQuery!=""||u.Fragment!=""{return nil,errors.New("invalid KEYGATE_URL")}
 if !identifierPattern.MatchString(product){return nil,errors.New("invalid KEYGATE_PRODUCT_ID")}
 key,err:=hex.DecodeString(publicKey);if err!=nil||len(key)!=ed25519.PublicKeySize{return nil,errors.New("KEYGATE_PUBLIC_KEY must be 32-byte hex")}
 enc,err:=hex.DecodeString(encryptionKey);if err!=nil||len(enc)!=32{return nil,errors.New("LICENSE_ENCRYPTION_KEY must be 32-byte hex")}
 block,err:=aes.NewCipher(enc);if err!=nil{return nil,err};seal,err:=cipher.NewGCM(block);if err!=nil{return nil,err}
 return &Client{URL:strings.TrimRight(base,"/"),APIKey:apiKey,ProductID:product,Key:ed25519.PublicKey(key),seal:seal,HTTP:&http.Client{Timeout:12*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}},nil
}
func(c *Client) Encrypt(key,subject string)([]byte,error){
 if c==nil||c.seal==nil{return nil,ErrUnavailable};nonce:=make([]byte,c.seal.NonceSize());if _,err:=rand.Read(nonce);err!=nil{return nil,err}
 return c.seal.Seal(nonce,nonce,[]byte(key),[]byte(subject)),nil
}
func(c *Client) Decrypt(data []byte,subject string)(string,error){
 if c==nil||c.seal==nil{return "",ErrUnavailable};n:=c.seal.NonceSize();if len(data)<n+c.seal.Overhead(){return "",ErrUnavailable}
 p,err:=c.seal.Open(nil,data[:n],data[n:],[]byte(subject));if err!=nil{return "",ErrUnavailable};return string(p),nil
}
func(c *Client) call(ctx context.Context,method,path string,body any,admin bool)(json.RawMessage,error){
 if c==nil||c.HTTP==nil||admin&&c.APIKey==""{return nil,ErrUnavailable}
 var reader io.Reader
 if body!=nil{b,err:=json.Marshal(body);if err!=nil{return nil,err};reader=bytes.NewReader(b)}
 req,err:=http.NewRequestWithContext(ctx,method,c.URL+"/api/v1"+path,reader);if err!=nil{return nil,ErrUnavailable}
 req.Header.Set("Accept","application/json");if body!=nil{req.Header.Set("Content-Type","application/json")}
 if admin{req.Header.Set("Authorization","Bearer "+c.APIKey)}
 resp,err:=c.HTTP.Do(req);if err!=nil{return nil,ErrUnavailable};defer resp.Body.Close()
 if resp.StatusCode==204{return json.RawMessage("{}"),nil}
 if resp.StatusCode>=500||resp.StatusCode==429||admin&&(resp.StatusCode==401||resp.StatusCode==403){return nil,ErrUnavailable}
 if resp.StatusCode<200||resp.StatusCode>=300{return nil,ErrDenied}
 raw,err:=io.ReadAll(io.LimitReader(resp.Body,2<<20));if err!=nil{return nil,ErrUnavailable}
 var envelope struct{Success bool `json:"success"`;Data json.RawMessage `json:"data"`}
 if json.Unmarshal(raw,&envelope)!=nil||!envelope.Success||len(envelope.Data)==0{return nil,ErrUnavailable}
 return envelope.Data,nil
}
func(c *Client) parseToken(token,subject string)(Claims,error){
 var data Claims;payload,sig,ok:=strings.Cut(token,".");if !ok{return data,ErrDenied}
 signature,err:=base64.RawURLEncoding.DecodeString(sig);if err!=nil||len(c.Key)!=ed25519.PublicKeySize||!ed25519.Verify(c.Key,[]byte(payload),signature){return data,ErrDenied}
 raw,err:=base64.RawURLEncoding.DecodeString(payload);if err!=nil||json.Unmarshal(raw,&data)!=nil{return data,ErrDenied}
 if data.Identifier!=subject||data.ProductID!=c.ProductID||data.LicenseID==""||data.Status!="active"||data.Expires<=time.Now().Unix(){return data,ErrDenied};return data,nil
}
func(c *Client) Verify(ctx context.Context,action,key,subject string)(Claims,error){
 if action!="activate"&&action!="verify"{return Claims{},ErrDenied}
 body:=map[string]string{"license_key":key,"identifier":subject}
 if action=="activate"{body["identifier_type"]="user";body["label"]="AniSeyra account"}
 raw,err:=c.call(ctx,http.MethodPost,"/license/"+action,body,false);if err!=nil{return Claims{},err}
 var response struct{Status string `json:"status"`;Token string `json:"token"`}
 if json.Unmarshal(raw,&response)!=nil||response.Token==""{return Claims{},ErrUnavailable}
 if action=="verify"&&response.Status!="active"{return Claims{},ErrDenied}
 if action=="activate"&&response.Status!="activated"&&response.Status!="already_activated"{return Claims{},ErrDenied}
 return c.parseToken(response.Token,subject)
}
func(c *Client) Action(ctx context.Context,id,action string)error{
 if !identifierPattern.MatchString(id)||(action!="suspend"&&action!="reinstate"&&action!="revoke"){return ErrDenied}
 _,err:=c.call(ctx,http.MethodPost,"/admin/licenses/"+id+"/"+action,map[string]any{},true);return err
}
