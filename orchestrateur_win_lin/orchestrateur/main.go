package main
import("context";"encoding/json";"flag";"log";"net";"net/http";"net/url";"os";"os/signal";"path/filepath";"syscall";"time")
type Config struct{Listen string;Data string;Collector string;Engines map[string]string;Viewers map[string]string;User string;Margin int64;AdHocRetentionDays int;ReleaseRetentionDays int}
func logError(e error){log.Print(e)}
func validURL(v string)bool{u,e:=url.Parse(v);return e==nil&&u.Host!=""&&u.User==nil&&(u.Scheme=="https"||u.Scheme=="http"&&net.ParseIP(u.Hostname()).IsLoopback())}
func main(){
 file:=flag.String("config","config.json","configuration JSON");flag.Parse();b,e:=os.ReadFile(*file);if e!=nil{log.Fatal(e)};var c Config;if e=json.Unmarshal(b,&c);e!=nil{log.Fatal(e)}
 host,_,e:=net.SplitHostPort(c.Listen);if e!=nil||!net.ParseIP(host).IsLoopback(){log.Fatal("Listen doit être une adresse loopback derrière le proxy HTTPS")}
 if c.User==""||c.Data==""||c.Margin<=0||!validURL(c.Collector){log.Fatal("Configuration incomplète")}
 for _,m:=range motors{if !validURL(c.Engines[m]){log.Fatal("URL moteur invalide : ",m)}}
 for _,u:=range c.Viewers{if !validURL(u){log.Fatal("URL viewer invalide")}}
 for _,k:=range []string{"TNR_API_TOKEN","TNR_INGESTION_TOKEN","TNR_COLLECTOR_TOKEN","TNR_WEB_PASSWORD"}{if os.Getenv(k)==""{log.Fatal(k," requis")}}
 s,e:=openStore(c.Data);if e!=nil{log.Fatal(e)};defer s.lock.Close()
 temps,e:=filepath.Glob(filepath.Join(s.root,"tmp","blob-*"));if e!=nil{log.Fatal(e)};for _,f:=range temps{if e=os.Remove(f);e!=nil{log.Fatal(e)}}
 a:=&App{s:s,c:c,client:&http.Client{Timeout:20*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}}
 ctx,cancel:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer cancel()
 go func(){for ctx.Err()==nil{for _,r:=range a.s.view().Runs{
  days:=c.AdHocRetentionDays;if r.Mode=="release"{days=c.ReleaseRetentionDays}
  if days>0&&!r.Purged&&!r.Finished.IsZero()&&time.Now().After(r.Finished.AddDate(0,0,days)){if err:=a.purgeInputs(r.ID);err!=nil{logError(err)}}
 };select{case <-ctx.Done():return;case <-time.After(time.Hour):}}}()
 go periodic(ctx,func(){a.collect(ctx)});for _,m:=range motors{motor:=m;go periodic(ctx,func(){a.engine(ctx,motor)})}
 server:=&http.Server{Addr:c.Listen,Handler:a.handler(),ReadHeaderTimeout:10*time.Second,ReadTimeout:time.Hour,IdleTimeout:60*time.Second}
 go func(){<-ctx.Done();stop,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel();server.Shutdown(stop)}()
 log.Print("Calypso TNR sur ",c.Listen);if e=server.ListenAndServe();e!=nil&&e!=http.ErrServerClosed{log.Fatal(e)}
}
