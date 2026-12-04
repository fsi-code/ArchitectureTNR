package main

import(
 "context"
 "crypto/subtle"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "log"
 "net"
 "net/http"
 "net/url"
 "os"
 "os/signal"
 "path"
 "reflect"
 "regexp"
 "sort"
 "strings"
 "syscall"
 "time"
)
var idRE=regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$")
var hostRE=regexp.MustCompile("^([A-Za-z0-9_][A-Za-z0-9_.-]*@)?[A-Za-z0-9][A-Za-z0-9.-]*$")
func loopback(host string)bool{ip:=net.ParseIP(host);return host=="localhost"||(ip!=nil&&ip.IsLoopback())}
func validate(c *Config)error{
 if c.Workers==0{c.Workers=2};if c.PollSeconds==0{c.PollSeconds=10};if c.TimeoutSeconds==0{c.TimeoutSeconds=3600}
 if c.Workers<1||c.Workers>128||c.TimeoutSeconds<1||c.TimeoutSeconds>604800||c.PollSeconds<1||c.PollSeconds>86400{return fmt.Errorf("invalid worker count or timeout")}
 host,_,e:=net.SplitHostPort(c.Listen);if e!=nil{return e}
 if (c.Cert=="")!=(c.Key=="")||c.Cert==""&&!loopback(host){return fmt.Errorf("TLS required except on loopback")}
 u,e:=url.Parse(c.Orchestrator);if e!=nil||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""||!(u.Scheme=="https"||u.Scheme=="http"&&loopback(u.Hostname())){return fmt.Errorf("invalid orchestrator URL")}
 if c.StateDir==""||len(c.Environments)==0{return fmt.Errorf("missing state directory or environments")}
 for name,env:=range c.Environments{
 if !idRE.MatchString(name)||!hostRE.MatchString(env.Host)||!path.IsAbs(env.Root)||env.Root=="/"||path.Clean(env.Root)!=env.Root||strings.ContainsRune(env.Root,0){return fmt.Errorf("invalid environment %s",name)}
 for k,dirs:=range env.Scopes{if k!="CSV"&&k!="CRE"&&k!="GBISML"||len(dirs)==0{return fmt.Errorf("invalid scope %s/%s",name,k)};for _,d:=range dirs{if d!="."&&!relative(d){return fmt.Errorf("invalid scope directory")}}}
 };return nil
}
func(s *Service)validCommand(c *Command)bool{
 if !idRE.MatchString(c.Run)||c.Ref==c.Candidate||len(c.Comparators)==0{return false}
 sort.Strings(c.Comparators);for i,k:=range c.Comparators{if i>0&&k==c.Comparators[i-1]{return false};for _,name:=range []string{c.Ref,c.Candidate}{if len(s.cfg.Environments[name].Scopes[k])==0{return false}}};return true
}
func jsonReply(w http.ResponseWriter,status int,v interface{}){w.Header().Set("Content-Type","application/json");w.WriteHeader(status);json.NewEncoder(w).Encode(v)}
func reject(w http.ResponseWriter,status int,code,message string){jsonReply(w,status,Problem{code,message,status>=500,"",""})}
func(s *Service)ServeHTTP(w http.ResponseWriter,r *http.Request){
 if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")),[]byte("Bearer "+s.incoming))!=1{reject(w,401,"unauthorized","invalid service credentials");return}
 const prefix="/v1/collections/";id:=strings.TrimPrefix(r.URL.Path,prefix);if id==r.URL.Path||!idRE.MatchString(id){reject(w,404,"not_found","unknown resource");return}
 switch r.Method{case "GET":j,ok:=s.store.get(id);if !ok{reject(w,404,"not_found","unknown collection");return};jsonReply(w,200,j.Status)
 case "PUT":
 var c Command;d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,65536));d.DisallowUnknownFields()
 if d.Decode(&c)!=nil||d.Decode(&struct{}{})!=io.EOF{reject(w,400,"invalid_json","invalid command body");return};if !s.validCommand(&c){reject(w,422,"invalid_command","invalid run, pair or comparator scope");return}
 s.store.mu.Lock();existing,ok:=s.store.jobs[id];if ok{s.store.mu.Unlock();if !reflect.DeepEqual(existing.Command,c){reject(w,409,"command_conflict","collection id already used");return};jsonReply(w,200,existing.Status);return}
 j:=Job{Status:Status{ID:id,Run:c.Run,State:"accepted"},Command:c}
 err:=s.store.save(j);s.store.mu.Unlock();if err!=nil{log.Print(err);reject(w,503,"state_unavailable","cannot persist command");return}
 go s.run(j);w.Header().Set("Location",prefix+id);jsonReply(w,202,j.Status)
 default:w.Header().Set("Allow","GET, PUT");reject(w,405,"method_not_allowed","use GET or PUT")}
}
func main(){
 file:=flag.String("config","collecteur.json","configuration JSON");flag.Parse()
 data,e:=os.Open(*file);if e!=nil{log.Fatal(e)};d:=json.NewDecoder(data);d.DisallowUnknownFields();var cfg Config
 if e=d.Decode(&cfg);e!=nil{log.Fatal(e)};data.Close();if e=validate(&cfg);e!=nil{log.Fatal(e)}
 in,out:=os.Getenv("TNR_COLLECTOR_TOKEN"),os.Getenv("TNR_INGESTION_TOKEN");if in==""||out==""{log.Fatal("set TNR_COLLECTOR_TOKEN and TNR_INGESTION_TOKEN")}
 st,e:=openStore(cfg.StateDir);if e!=nil{log.Fatal(e)}
 ctx,cancel:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer cancel()
 client:=&http.Client{Timeout:time.Duration(cfg.TimeoutSeconds)*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 s:=&Service{cfg,st,SSH{},client,in,out,ctx,make(chan struct{},cfg.Workers)}
 var pending []Job;for _,j:=range st.jobs{if j.Status.State!="completed"&&j.Status.State!="failed"{pending=append(pending,j)}}
 for _,j:=range pending{go s.run(j)}
 srv:=&http.Server{Addr:cfg.Listen,Handler:s,ReadTimeout:30*time.Second,ReadHeaderTimeout:10*time.Second,IdleTimeout:60*time.Second}
 go func(){<-ctx.Done();stop,c:=context.WithTimeout(context.Background(),5*time.Second);defer c();srv.Shutdown(stop)}()
 log.Printf("collecteur listening on %s",cfg.Listen)
 if cfg.Cert!=""{e=srv.ListenAndServeTLS(cfg.Cert,cfg.Key)}else{e=srv.ListenAndServe()};if e!=nil&&e!=http.ErrServerClosed{log.Fatal(e)}
}
