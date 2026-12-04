package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)
type fixtureSources struct{opens int32}
func digest(b []byte)string{h:=sha256.Sum256(b);return hex.EncodeToString(h[:])}
func(f *fixtureSources)List(_ context.Context,e Environment,_ []string)([]Entry,error){return []Entry{{e.Host+".csv",3,digest([]byte("abc"))}},nil}
func(f *fixtureSources)Open(context.Context,Environment,string)(io.ReadCloser,error){atomic.AddInt32(&f.opens,1);return io.NopCloser(strings.NewReader("abc")),nil}

func TestWorkflow(t *testing.T){
 for _,mode:=range []string{"normal","lost_ack","source_changed","already_present"}{
 t.Run(mode,func(t *testing.T){
 hash:=digest([]byte("abc"));var gotBlob,finished int32
 mock:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Authorization")!="Bearer out"{t.Error("wrong credential")}
 switch r.URL.Path{
 case "/v1/ingestions/c1/manifest":
 var m Manifest;if e:=json.NewDecoder(r.Body).Decode(&m);e!=nil||len(m.Ref.Files)!=1||len(m.Candidate.Files)!=1||m.Ref.Files[0].Path==m.Candidate.Files[0].Path{t.Error("bad manifest")}
 fmt.Fprint(w,`{"state":"waiting_for_space","missing":[]}`)
 case "/v1/ingestions/c1/plan":
 missing:=[]string{};if atomic.LoadInt32(&gotBlob)==0&&mode!="already_present"{missing=append(missing,hash)}
 json.NewEncoder(w).Encode(Plan{State:"reserved",Reservation:"r1",Missing:missing})
 case "/v1/ingestions/c1/blobs/"+hash:
 b,e:=io.ReadAll(r.Body);if e!=nil||r.ContentLength!=3||digest(b)!=hash||r.Header.Get("X-Reservation-Id")!="r1"{t.Error("wrong blob")}
 if mode=="source_changed"{w.WriteHeader(422);return};atomic.AddInt32(&gotBlob,1);if mode=="lost_ack"{w.WriteHeader(503);return};w.WriteHeader(201)
 case "/v1/ingestions/c1/completion":atomic.StoreInt32(&finished,1);w.WriteHeader(204)
 default:t.Errorf("unexpected route %s",r.URL.Path);w.WriteHeader(404)}
 }));defer mock.Close()
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 dir:=t.TempDir();st,e:=openStore(dir);if e!=nil{t.Fatal(e)};defer st.lock.Close()
 src:=&fixtureSources{}
 cfg:=Config{Orchestrator:mock.URL,TimeoutSeconds:5,PollSeconds:1,Environments:map[string]Environment{}}
 for _,name:=range []string{"Dev1","Hom1"}{cfg.Environments[name]=Environment{Host:name,Scopes:map[string][]string{"CSV":{"."}}}}
 s:=&Service{cfg,st,src,mock.Client(),"in","out",ctx,make(chan struct{},1)}
 submit:=func(run string)int{r:=httptest.NewRequest("PUT","/v1/collections/c1",strings.NewReader(fmt.Sprintf(`{"run_id":"%s","reference_env":"Dev1","candidate_env":"Hom1","comparators":["CSV"]}`,run)));r.Header.Set("Authorization","Bearer in");w:=httptest.NewRecorder();s.ServeHTTP(w,r);return w.Code}
 if submit("r")!=202||submit("r")!=200||submit("another")!=409{t.Fatal("command replay invalid")}
 deadline:=time.Now().Add(12*time.Second)
 for {
 j,_:=st.get("c1")
 if j.Status.State=="waiting_for_space"&&atomic.LoadInt32(&gotBlob)==0&&j.Status.Confirmed!=nil{t.Fatal("unexpected confirmation")}
 if j.Status.State=="failed"{if mode!="source_changed"||j.Status.Err.Code!="source_changed"{t.Fatalf("failure: %+v",j.Status.Err)};break}
 if j.Status.State=="completed"{if mode=="source_changed"||atomic.LoadInt32(&finished)!=1||*j.Status.Remaining!=0{t.Fatal("invalid completion")};break}
 if time.Now().After(deadline){t.Fatal("workflow timed out")};time.Sleep(10*time.Millisecond)
 }
 want:=int32(1);if mode=="already_present"{want=0};if atomic.LoadInt32(&src.opens)!=want{t.Fatal("unexpected transfer count")}
 })
 }
}

func TestReloadAndResume(t *testing.T) {
 dir := t.TempDir()
 first, err := openStore(dir)
 if err != nil {t.Fatal(err)}
 j := Job{Status:Status{ID:"reprise",Run:"r",State:"transferring"},Command:Command{Run:"r"},Registered:true,Manifest:&Manifest{Run:"r",Ref:Side{Env:"Dev1",Files:[]Entry{}},Candidate:Side{Env:"Hom1",Files:[]Entry{}}}}
 if err=first.update(j); err!=nil {t.Fatal(err)}
 first.lock.Close()
 store,err:=openStore(dir)
 if err!=nil {t.Fatal(err)}
 defer store.lock.Close()
 restored,ok:=store.get("reprise")
 if !ok||restored.Manifest==nil {t.Fatal("missing durable inventory")}
 mock:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method!="GET"||r.URL.Path!="/v1/ingestions/reprise/plan"{t.Error("expected reconciliation by GET")}
  fmt.Fprint(w,`{"state":"completed","missing":[]}`)
 }))
 defer mock.Close()
 s:=&Service{cfg:Config{Orchestrator:mock.URL},store:store,client:mock.Client(),ctx:context.Background()}
 if _,err=s.step(&restored);err!=nil||restored.Status.State!="completed"{t.Fatal("reconciliation failed",err)}
}

func TestExclusiveStateDirectory(t *testing.T) {
	dir := t.TempDir()
	first, err := openStore(dir)
	if err != nil { t.Fatal(err) }
	second, err := openStore(dir)
	if err == nil {
		second.lock.Close()
		first.lock.Close()
		t.Fatal("two collectors acquired the same state directory")
	}
	if err := first.lock.Close(); err != nil { t.Fatal(err) }
	reopened, err := openStore(dir)
	if err != nil { t.Fatal(err) }
	reopened.lock.Close()
}
