package main
import("bytes";"context";"encoding/json";"fmt";"io";"net/http";"os";"path/filepath";"strings";"time")
func(a *App)remote(ctx context.Context,method,url,token string,in,out any)(int,error){
 var body io.Reader;if in!=nil{b,e:=json.Marshal(in);if e!=nil{return 0,e};body=bytes.NewReader(b)}
 req,e:=http.NewRequestWithContext(ctx,method,url,body);if e!=nil{return 0,e};req.Header.Set("Content-Type","application/json")
 if token!=""{req.Header.Set("Authorization","Bearer "+token)}
 resp,e:=a.client.Do(req);if e!=nil{return 0,e};defer resp.Body.Close()
 if resp.StatusCode/100!=2{return resp.StatusCode,fmt.Errorf("HTTP %d",resp.StatusCode)}
 if out!=nil{b,e:=io.ReadAll(io.LimitReader(resp.Body,(8<<20)+1));if e!=nil{return resp.StatusCode,e};if len(b)>8<<20{return resp.StatusCode,fmt.Errorf("réponse supérieure à 8 Mio")};e=json.Unmarshal(b,out);return resp.StatusCode,e};return resp.StatusCode,nil
}
func(a *App)collect(ctx context.Context){
 d:=a.s.view();for _,r:=range d.Runs{if r.Phase!="collecting"&&r.Phase!="waiting_for_space"{continue}
 url:=strings.TrimRight(a.c.Collector,"/")+"/v1/collections/"+r.ID
 var status struct{State string; Error *struct{Message string}}
 code,e:=a.remote(ctx,"GET",url,os.Getenv("TNR_COLLECTOR_TOKEN"),nil,&status)
 if code==404{cmd:=map[string]any{"run_id":r.ID,"reference_env":r.Reference,"candidate_env":r.Candidate,"comparators":r.Motors};code,e=a.remote(ctx,"PUT",url,os.Getenv("TNR_COLLECTOR_TOKEN"),cmd,&status)}
 if e!=nil&&ctx.Err()!=nil{return}
 failed:=status.State=="failed"||code==422||code==409
 msg:="";if e!=nil{msg="Collecteur : "+e.Error()};if status.Error!=nil{msg=status.Error.Message}
 if !failed&&msg==""{continue};if r.Note==msg&&!failed{continue}
 err:=a.s.change(func(d *Database)error{v:=d.find(r.ID);if v.Phase!="collecting"&&v.Phase!="waiting_for_space"{return nil};v.Note=msg;if failed{v.Phase="failed";v.Finished=time.Now().UTC();for i:=range v.Tasks{v.Tasks[i].State="failed";v.Tasks[i].Note="Collecte interrompue"}};return nil});if err!=nil{logError(err)}
 }
}
func choose(d Database,m string)(Run,Task,bool){
 // A task already submitted keeps its global motor slot, including after a restart.
 for _,active:=range []bool{true,false}{for _,r:=range d.Runs{
 if r.Phase!="processing"&&r.Phase!="queued"{continue}
 ready:=true;for _,t:=range r.Tasks{
 if t.Motor==m&&((active&&t.State=="running")||(!active&&t.State=="queued"&&ready)){return r,t,true}
 if r.Sequential&&t.State!="completed"&&t.State!="failed"{ready=false}
 }}}
 return Run{},Task{},false
}
func(a *App)taskUpdate(k,id,state,verdict,note string)error{return a.s.change(func(d *Database)error{r:=d.find(k);for i:=range r.Tasks{t:=&r.Tasks[i];if t.ID==id{t.State=state;t.Note=note;t.Verdict=verdict;r.rollup();return nil}};return fmt.Errorf("tâche inconnue")})}
type EngineResult struct{State string `json:"state"`;Verdict string `json:"verdict"`;Message string `json:"message"`;Report json.RawMessage `json:"report"`}
func(a *App)engine(ctx context.Context,m string){
 r,t,ok:=choose(a.s.view(),m);if !ok{return}
 if t.State!="running"{if e:=a.taskUpdate(r.ID,t.ID,"running","","");e!=nil{logError(e);return}}
 url:=strings.TrimRight(a.c.Engines[m],"/")+"/v1/tasks/"+t.ID
 token:=os.Getenv("TNR_ENGINE_TOKEN");var result EngineResult
 code,e:=a.remote(ctx,"GET",url,token,nil,&result)
 if code==404{
 dir:=filepath.Join(a.s.root,"runs",r.ID)
 payload:=map[string]string{"task_id":t.ID,"run_id":r.ID,"campaign_id":r.CampaignID,"iteration_id":r.IterationID,"prod_dir":filepath.Join(dir,"ref"),"release_dir":filepath.Join(dir,"candidat")}
 code,e=a.remote(ctx,"PUT",url,token,payload,&result)
 }
 if ctx.Err()!=nil{return}
 state,verdict,note:="running","",""
 switch{
 case e!=nil:note="Réconciliation moteur : "+e.Error();if code==422{state="failed"}
 case result.State=="failed":state="failed";note=result.Message
 case result.State=="completed":
 if len(result.Report)==0||string(result.Report)=="null"{note="Rapport attendu du moteur";break}
 if e=atomicWrite(filepath.Join(a.s.root,"reports",t.ID+".json"),result.Report);e!=nil{note=e.Error();break};state="completed";verdict=result.Verdict
 case result.State=="running"||result.State=="queued":note=result.Message
 default:note="État moteur inconnu"}
 if state!=t.State||note!=t.Note||verdict!=t.Verdict{if e=a.taskUpdate(r.ID,t.ID,state,verdict,note);e!=nil{logError(e)}}
}
func periodic(ctx context.Context,fn func()){for ctx.Err()==nil{fn();select{case <-ctx.Done():return;case <-time.After(2*time.Second):}}}
