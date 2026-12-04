package main
import("crypto/subtle";"embed";"encoding/json";"errors";"io";"io/fs";"net/http";"os";"path/filepath";"reflect";"strings";"time";"sync")
type App struct{s *Store;c Config; client *http.Client; disk sync.Mutex}
type fault struct{status int; msg string}
func(f fault)Error()string{return f.msg}
func fail(n int,msg string)error{return fault{n,msg}}
type endpoint func(http.ResponseWriter,*http.Request)error
func wrap(fn endpoint)http.HandlerFunc{return func(w http.ResponseWriter,r *http.Request){if err:=fn(w,r);err!=nil{code:=500;msg:="Erreur interne";var f fault;if errors.As(err,&f){code=f.status;msg=f.msg}else{logError(err)};reply(w,code,map[string]string{"message":msg})}}}
func reply(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(status);json.NewEncoder(w).Encode(v)}
func decode(w http.ResponseWriter,r *http.Request,v any,limit int64)error{d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,limit));d.DisallowUnknownFields();if d.Decode(v)!=nil||d.Decode(&struct{}{})!=io.EOF{return fail(400,"JSON invalide ou trop volumineux")};return nil}
func(a *App)create(w http.ResponseWriter,r *http.Request)error{
 var c Command;if e:=decode(w,r,&c,65536);e!=nil{return e};if e:=c.normalize();e!=nil{return fail(422,e.Error())}
 key:=r.Header.Get("Idempotency-Key");if key==""||len(key)>160{return fail(400,"Idempotency-Key requis (160 caractères maximum)")}
 var run Run;status:=202
 e:=a.s.change(func(d *Database)error{for _,old:=range d.Runs{if old.Key==key{if !reflect.DeepEqual(old.Command,c){return fail(409,"Clé déjà utilisée pour une demande différente")};run=old;status=200;return nil}}
 run=Run{ID:id(),Command:c,Created:time.Now().UTC(),Phase:"collecting",Key:key}
 if c.Mode=="release"{
  if d.Campaigns==nil{d.Campaigns=map[string]*Campaign{}}
  campaign:=d.Campaigns[c.Campaign]
  if campaign==nil{campaign=&Campaign{ID:id(),Name:c.Campaign,Iterations:map[string]string{}};d.Campaigns[c.Campaign]=campaign}
  if campaign.Iterations[c.Iteration]==""{campaign.Iterations[c.Iteration]=id()}
  run.CampaignID=campaign.ID;run.IterationID=campaign.Iterations[c.Iteration]
 }
 for _,m:=range c.Motors{run.Tasks=append(run.Tasks,Task{ID:id(),Motor:m,State:"pending"})};d.Runs=append(d.Runs,run);return nil})
 if e!=nil{return e};w.Header().Set("Location","/v1/runs/"+run.ID);run.Key="";reply(w,status,run);return nil
}
func same(a,b string)bool{return subtle.ConstantTimeCompare([]byte(a),[]byte(b))==1}
//go:embed web/*
var assets embed.FS
func(a *App)handler()http.Handler{
 mux:=http.NewServeMux();files,_:=fs.Sub(assets,"web");mux.Handle("GET /",http.FileServer(http.FS(files)))
 mux.HandleFunc("POST /v1/runs",wrap(a.create))
 mux.HandleFunc("GET /v1/runs",func(w http.ResponseWriter,r *http.Request){d:=a.s.view();list:=make([]Run,0,len(d.Runs));for i:=len(d.Runs)-1;i>=0;i--{v:=d.Runs[i];v.Key="";list=append(list,v)};reply(w,200,list)})
 mux.HandleFunc("GET /v1/runs/{id}",wrap(func(w http.ResponseWriter,r *http.Request)error{d:=a.s.view();v:=d.find(r.PathValue("id"));if v==nil{return fail(404,"Run inconnu")};copy:=*v;copy.Key="";reply(w,200,copy);return nil}))
 mux.HandleFunc("GET /v1/catalog",func(w http.ResponseWriter,r *http.Request){reply(w,200,map[string]any{"environments":environments,"comparators":motors,"viewers":a.c.Viewers})})
 mux.HandleFunc("GET /v1/reports/{id}",wrap(func(w http.ResponseWriter,r *http.Request)error{v:=r.PathValue("id");if !isID(v){return fail(404,"Rapport inconnu")};f,e:=os.Open(filepath.Join(a.s.root,"reports",v+".json"));if e!=nil{return fail(404,"Rapport indisponible")};defer f.Close();w.Header().Set("Content-Type","application/json");_,e=io.Copy(w,f);return e}))
 mux.HandleFunc("DELETE /v1/runs/{id}/inputs",wrap(a.purge))
 mux.HandleFunc("PUT /v1/ingestions/{id}/manifest",wrap(a.manifest))
 mux.HandleFunc("GET /v1/ingestions/{id}/plan",wrap(a.plan))
 mux.HandleFunc("PUT /v1/ingestions/{id}/blobs/{hash}",wrap(a.blob))
 mux.HandleFunc("PUT /v1/ingestions/{id}/completion",wrap(a.complete))
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("Cache-Control","no-store");w.Header().Set("Content-Security-Policy","default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
 if strings.HasPrefix(r.URL.Path,"/v1/ingestions/"){if !same(r.Header.Get("Authorization"),"Bearer "+os.Getenv("TNR_INGESTION_TOKEN")){http.Error(w,"Unauthorized",401);return}
 }else if !same(r.Header.Get("Authorization"),"Bearer "+os.Getenv("TNR_API_TOKEN")){
 user,pw,ok:=r.BasicAuth();if !ok||!same(user,a.c.User)||!same(pw,os.Getenv("TNR_WEB_PASSWORD")){w.Header().Set("WWW-Authenticate",`Basic realm="Calypso TNR", charset="UTF-8"`);http.Error(w,"Authentification requise",401);return}
 if r.Method!="GET"&&r.Method!="HEAD"&&r.Header.Get("X-TNR-UI")!="1"{http.Error(w,"En-tête UI requis",403);return}
 };mux.ServeHTTP(w,r)})
}
