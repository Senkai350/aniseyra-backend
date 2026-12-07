package main

import (
 "context"
 "errors"
 "log/slog"
 "net/http"
 "os"
 "os/signal"
 "strconv"
 "syscall"
 "time"

 "github.com/Senkai350/aniseyra-backend/internal/auth"
 "github.com/Senkai350/aniseyra-backend/internal/config"
 "github.com/Senkai350/aniseyra-backend/internal/httpapi"
 "github.com/Senkai350/aniseyra-backend/internal/licensing"
 "github.com/Senkai350/aniseyra-backend/internal/store"
)

func env(name,fallback string)string{if value:=os.Getenv(name);value!=""{return value};return fallback}
func main(){if err:=run();err!=nil{slog.Error("server stopped","error",err);os.Exit(1)}}
func run()error{
 ctx,cancel:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer cancel()
 dsn,err:=config.DatabaseDSN();if err!=nil{return err}
 path:=env("STORAGE_DIR","./data/builds")
 if err:=os.MkdirAll(path,0700);err!=nil{return err}
 publishToken:=os.Getenv("RELEASE_UPLOAD_TOKEN")
 if publishToken!=""&&len(publishToken)<32{return errors.New("RELEASE_UPLOAD_TOKEN must contain at least 32 characters")}
 docs,err:=strconv.ParseBool(env("ENABLE_DOCS","false"));if err!=nil{return errors.New("invalid ENABLE_DOCS")}
 signer,err:=licensing.NewSigner(os.Getenv("LICENSE_SIGNING_SEED"));if err!=nil{return err}
 startup,stop:=context.WithTimeout(ctx,60*time.Second);defer stop()
 db,err:=store.Open(startup,dsn);if err!=nil{return err};defer db.Close()
 a:=auth.Service{DB:db}
 if err=a.Bootstrap(startup,os.Getenv("BOOTSTRAP_ADMIN_LOGIN"),os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"));err!=nil{return err}
 api:=&httpapi.Server{DB:db,Auth:a,Signer:signer,StorageDir:path,PublishToken:publishToken,EnableDocs:docs}
 server:=&http.Server{Addr:env("HTTP_ADDR","127.0.0.1:8080"),Handler:api.Handler(),ReadHeaderTimeout:10*time.Second,ReadTimeout:12*time.Minute,WriteTimeout:12*time.Minute,IdleTimeout:60*time.Second,MaxHeaderBytes:32768}
 go func(){
  ticker:=time.NewTicker(time.Hour);defer ticker.Stop()
  for{select{case <-ctx.Done():return;case <-ticker.C:
   cleanup,c:=context.WithTimeout(ctx,10*time.Second);_,err:=db.ExecContext(cleanup,"DELETE FROM sessions WHERE expires_at<=now()");if err!=nil{slog.Warn("session cleanup failed")};_,err=db.ExecContext(cleanup,"DELETE FROM license_challenges WHERE expires_at<=now()");c();if err!=nil{slog.Warn("license challenge cleanup failed")}
  }}
 }()
 done:=make(chan error,1)
 go func(){slog.Info("AniSeyra API listening","address",server.Addr);done<-server.ListenAndServe()}()
 select{
 case err=<-done:if !errors.Is(err,http.ErrServerClosed){return err};return nil
 case <-ctx.Done():
  shutdown,c:=context.WithTimeout(context.Background(),20*time.Second);defer c()
  return server.Shutdown(shutdown)
 }
}
