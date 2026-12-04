package main

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"
)
func TestReleaseIngestion(t *testing.T){
 for _,key:=range []string{"TNR_API_TOKEN","TNR_INGESTION_TOKEN"}{t.Setenv(key,key)}
 store,err:=openStore(t.TempDir());if err!=nil{t.Fatal(err)};defer store.lock.Close()
 app:=&App{s:store,c:Config{Margin:1}};handler:=app.handler()
 call:=func(method,path,token string,body []byte,headers map[string]string)*httptest.ResponseRecorder{
 r:=httptest.NewRequest(method,path,bytes.NewReader(body));r.Header.Set("Authorization","Bearer "+token);for k,v:=range headers{r.Header.Set(k,v)};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w}
 submit:=func(key string)*httptest.ResponseRecorder{return call("POST","/v1/runs","TNR_API_TOKEN",[]byte(`{"mode":"release","campaign":"R1","iteration":"I1"}`),map[string]string{"Idempotency-Key":key})}
 w:=submit("once");if w.Code!=202{t.Fatal(w.Code,w.Body.String())};var run Run;if err=json.Unmarshal(w.Body.Bytes(),&run);err!=nil{t.Fatal(err)}
 if run.Reference!="Test3"||run.Candidate!="Test4"||len(run.Tasks)!=3||run.IterationID==""||submit("once").Code!=200{t.Fatal("release or replay")}
 path:="/v1/ingestions/"+run.ID;hash:=fmt.Sprintf("%x",sha256.Sum256([]byte("abc")));files:=[]Entry{{Path:"dir/a.csv",Size:3,Hash:hash}}
 manifest:=Manifest{Run:run.ID,Ref:Side{"Test3",files},Candidate:Side{"Test4",files}};b,_:=json.Marshal(manifest)
 ingest:=func(method,suffix string,b []byte,headers map[string]string)*httptest.ResponseRecorder{return call(method,path+suffix,"TNR_INGESTION_TOKEN",b,headers)}
 app.c.Margin=1<<62
 w=ingest("PUT","/manifest",b,nil);var plan struct{State string;Missing []string; Reservation string `json:"reservation_id"`}
 if w.Code!=201||json.Unmarshal(w.Body.Bytes(),&plan)!=nil||plan.State!="waiting_for_space"{t.Fatal(w.Code,w.Body.String())}
 app.c.Margin=1;w=ingest("GET","/plan",nil,nil);if json.Unmarshal(w.Body.Bytes(),&plan)!=nil||len(plan.Missing)!=1{t.Fatal("deduplication plan")}
 headers:=map[string]string{"X-Reservation-Id":plan.Reservation}
 if ingest("PUT","/blobs/"+hash,[]byte("bad"),headers).Code!=422{t.Fatal("digest mismatch accepted")}
 if ingest("PUT","/blobs/"+hash,[]byte("abc"),headers).Code!=201{t.Fatal("publish")}
 if ingest("PUT","/completion",nil,nil).Code!=204{t.Fatal("completion")}
 a,_:=os.Stat(filepath.Join(store.root,"runs",run.ID,"ref","dir","a.csv"));binfo,_:=os.Stat(filepath.Join(store.root,"runs",run.ID,"candidat","dir","a.csv"));if !os.SameFile(a,binfo){t.Fatal("deduplicated views")}
 if ingest("PUT","/completion",nil,nil).Code!=204{t.Fatal("replay")}
 if w=call(http.MethodDelete,"/v1/runs/"+run.ID+"/inputs","TNR_API_TOKEN",nil,nil);w.Code!=409{t.Fatal("purged active run")}
}
func TestQueue(t *testing.T){
 d:=Database{Runs:[]Run{{ID:"first",Phase:"processing",Tasks:[]Task{{Motor:"CSV",State:"running"}}},{ID:"second",Phase:"queued",Command:Command{Sequential:true},Tasks:[]Task{{Motor:"CSV",State:"queued"},{Motor:"CRE",State:"queued"}}}}}
 if r,_,ok:=choose(d,"CSV");!ok||r.ID!="first"{t.Fatal("occupied slot")}
 if _,_,ok:=choose(d,"CRE");ok{t.Fatal("sequential dependency")}
 d.Runs[1].Sequential=false;if _,_,ok:=choose(d,"CRE");!ok{t.Fatal("independent motor")}
}

func TestMotorReconcilesAndStoresReport(t *testing.T){
 store,err:=openStore(t.TempDir());if err!=nil{t.Fatal(err)};defer store.lock.Close()
 var submissions int
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/v1/tasks/task1"{t.Errorf("unexpected path %s",r.URL.Path)}
  if r.Method=="PUT"{submissions++;w.WriteHeader(503);return}
  if submissions==0{http.NotFound(w,r);return}
  reply(w,200,EngineResult{State:"completed",Verdict:"écarts",Report:json.RawMessage(`{"count":1}`)})
 }))
 defer server.Close()
 app:=&App{s:store,c:Config{Engines:map[string]string{"CSV":server.URL}},client:server.Client()}
 err=store.change(func(d *Database)error{d.Runs=append(d.Runs,Run{ID:"first",Phase:"queued",Tasks:[]Task{{ID:"task1",Motor:"CSV",State:"queued"}}});return nil});if err!=nil{t.Fatal(err)}
 app.engine(context.Background(),"CSV");app.engine(context.Background(),"CSV")
 d:=store.view();if submissions!=1||d.Runs[0].Phase!="completed"||d.Runs[0].Tasks[0].Verdict!="écarts"{t.Fatalf("invalid recovery %+v",d.Runs)}
 if _,err=os.Stat(filepath.Join(store.root,"reports","task1.json"));err!=nil{t.Fatal(err)}
}

func TestPlatformStorage(t *testing.T) {
	dir := t.TempDir()
	first, err := openStore(dir)
	if err != nil { t.Fatal(err) }
	defer first.lock.Close()
	if second, err := openStore(dir); err == nil {
		second.lock.Close()
		t.Fatal("duplicate instance acquired lock")
	}
	if _, err := availableBytes(dir); err != nil { t.Fatal(err) }
	dest := filepath.Join(dir, "snapshot")
	for _, value := range []string{"first", "replacement"} {
		if err := atomicWrite(dest, []byte(value)); err != nil { t.Fatal(err) }
		b, err := os.ReadFile(dest)
		if err != nil || string(b) != value { t.Fatal("invalid snapshot", err) }
	}
}
