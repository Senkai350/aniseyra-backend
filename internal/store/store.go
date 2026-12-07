package store

import (
 "context"
 "database/sql"
 "embed"
 "fmt"
 "io/fs"
 "sort"
 _ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Open(ctx context.Context,dsn string)(*sql.DB,error){
 db,err:=sql.Open("pgx",dsn);if err!=nil{return nil,err}
 db.SetMaxOpenConns(20);db.SetMaxIdleConns(5)
 if err=db.PingContext(ctx);err!=nil{db.Close();return nil,err}
 if err=Migrate(ctx,db);err!=nil{db.Close();return nil,err};return db,nil
}
func Migrate(ctx context.Context,db *sql.DB)error{
 tx,err:=db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 if _,err=tx.ExecContext(ctx,"SELECT pg_advisory_xact_lock(843291111)");err!=nil{return err}
 if _,err=tx.ExecContext(ctx,"CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now())");err!=nil{return err}
 names,err:=fs.Glob(migrations,"migrations/*.sql");if err!=nil{return err};sort.Strings(names)
 for _,name:=range names{
  var exists bool;if err=tx.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)",name).Scan(&exists);err!=nil{return err};if exists{continue}
  body,err:=migrations.ReadFile(name);if err!=nil{return err}
  if _,err=tx.ExecContext(ctx,string(body));err!=nil{return fmt.Errorf("migration %s: %w",name,err)}
  if _,err=tx.ExecContext(ctx,"INSERT INTO schema_migrations(version) VALUES($1)",name);err!=nil{return err}
 }
 return tx.Commit()
}
