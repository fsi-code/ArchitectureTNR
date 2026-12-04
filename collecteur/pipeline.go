package main
import(
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "sort"
 "strconv"
 "strings"
 "time"
 "log"
)
type remoteError struct{status int; op string; after time.Duration}
func(e *remoteError)Error()string{return fmt.Sprintf("ingestion %s: HTTP %d",e.op,e.status)}
type Service struct{ cfg Config; store *Store; src Sources; client *http.Client; incoming,outgoing string; ctx context.Context; slots chan struct{} }
func(s *Service) api(ctx context.Context,method,endpoint string,body io.Reader,length int64,reservation string,target interface{})error{
 req,e:=http.NewRequestWithContext(ctx,method,strings.TrimRight(s.cfg.Orchestrator,"/")+"/v1/ingestions/"+endpoint,body);if e!=nil{return e}
 req.Header.Set("Authorization","Bearer "+s.outgoing)
 if reservation!=""{req.Header.Set("X-Reservation-Id",reservation);req.Header.Set("Content-Type","application/octet-stream");req.ContentLength=length;if length==0{req.Body=http.NoBody}}else if body!=nil{req.Header.Set("Content-Type","application/json")}
 resp,e:=s.client.Do(req);if e!=nil{return e};defer resp.Body.Close()
 if resp.StatusCode<200||resp.StatusCode>=300{
 return &remoteError{resp.StatusCode,endpoint,retryAfter(resp.Header.Get("Retry-After"))}
 }
 if target!=nil{if e=json.NewDecoder(resp.Body).Decode(target);e!=nil{return fmt.Errorf("invalid ingestion response: %w",e)};if p,ok:=target.(*Plan);ok{p.delay=retryAfter(resp.Header.Get("Retry-After"))}}
 return nil
}
func retryAfter(value string)time.Duration{if n,e:=strconv.ParseInt(value,10,32);e==nil&&n>0{return time.Duration(n)*time.Second};if t,e:=http.ParseTime(value);e==nil&&time.Until(t)>0{return time.Until(t)};return 0}
func sleep(ctx context.Context,d time.Duration)bool{t:=time.NewTimer(d);defer t.Stop();select{case <-ctx.Done():return false;case <-t.C:return true}}
func(s *Service) persist(j Job)error{return s.store.update(j)}
func(s *Service) inventory(ctx context.Context,j Job)(*Manifest,error){
 side:=func(name,role string)(Side,error){
 env:=s.cfg.Environments[name];seen:=map[string]bool{};for _,c:=range j.Command.Comparators{for _,d:=range env.Scopes[c]{seen[d]=true}}
 var dirs []string;for d:=range seen{dirs=append(dirs,d)};sort.Strings(dirs)
 files,e:=s.src.List(ctx,env,dirs);if e!=nil{return Side{},&Problem{"source_unavailable",e.Error(),true,role,""}}
 return Side{name,files},nil}
 a,e:=side(j.Command.Ref,"reference");if e!=nil{return nil,e};b,e:=side(j.Command.Candidate,"candidate");if e!=nil{return nil,e}
 return &Manifest{j.Command.Run,a,b},nil
}
type location struct{env,role string;entry Entry}
func index(m *Manifest)(map[string]location,int64,error){
 files:=map[string]location{};var total int64
 for i,side:=range []Side{m.Ref,m.Candidate}{for _,f:=range side.Files{old,ok:=files[f.Hash];if ok&&old.entry.Size!=f.Size{return nil,0,fmt.Errorf("inconsistent sizes")};if !ok{if f.Size>(1<<63-1)-total{return nil,0,fmt.Errorf("size overflow")};total+=f.Size;files[f.Hash]=location{side.Env,[]string{"reference","candidate"}[i],f}}}}
 return files,total,nil
}
func(s *Service) transfer(ctx context.Context,id,reservation string,loc location)error{
 ctx,cancel:=context.WithTimeout(ctx,time.Duration(s.cfg.TimeoutSeconds)*time.Second);defer cancel()
 stream,e:=s.src.Open(ctx,s.cfg.Environments[loc.env],loc.entry.Path);if e!=nil{return e}
 // Keep ownership of the SSH process while the HTTP transport streams its stdout.
 var reader io.Reader = struct{io.Reader}{stream}
 if loc.entry.Size == 0 {
  // HTTP uses NoBody for zero length. Verify the source really exists and is empty.
  var probe [1]byte
  n, readErr := stream.Read(probe[:])
  waitErr := stream.Close()
  if n != 0 || readErr != io.EOF || waitErr != nil {
   return &Problem{"source_changed","empty source disappeared or changed",false,loc.role,loc.entry.Path}
  }
  reader = http.NoBody
 }
 e=s.api(ctx,"PUT",id+"/blobs/"+loc.entry.Hash,reader,loc.entry.Size,reservation,nil)
 cancel();if loc.entry.Size != 0 {stream.Close()}
 if e!=nil{var re *remoteError;if errors.As(e,&re)&&re.status==422{return &Problem{"source_changed","size or digest rejected by receiver",false,loc.role,loc.entry.Path}};return e}
 // An early 204 may occur when another worker has already published the object.

 return nil
}
func(s *Service)step(j *Job)(time.Duration,error){
 ctx:=s.ctx; id:=j.Status.ID
 if j.Manifest==nil{
 j.Status.State="inventorying";if e:=s.persist(*j);e!=nil{return 0,e}
 op,cancel:=context.WithTimeout(ctx,time.Duration(s.cfg.TimeoutSeconds)*time.Second);m,e:=s.inventory(op,*j);cancel();if e!=nil{return 0,e}
 j.Manifest=m;if e=s.persist(*j);e!=nil{return 0,e}
 }
 files,total,e:=index(j.Manifest);if e!=nil{return 0,e}
 var plan Plan
 if !j.Registered{
 data,e:=json.Marshal(j.Manifest);if e!=nil{return 0,e}
 e=s.api(ctx,"PUT",id+"/manifest",bytes.NewReader(data),0,"",&plan);if e!=nil{return 0,e}
 j.Registered=true
 }else{if e=s.api(ctx,"GET",id+"/plan",nil,0,"",&plan);e!=nil{return 0,e}}
 j.Status.Unique=num(total);j.Status.Files=num(int64(len(j.Manifest.Ref.Files)+len(j.Manifest.Candidate.Files)))
 switch plan.State{case "completed":j.Status.State="completed";j.Status.Remaining=num(0);if j.Status.Reused!=nil{j.Status.Confirmed=num(total-*j.Status.Reused)};return 0,s.persist(*j)
 case "waiting_for_space": j.Status.State="waiting_for_space";if e=s.persist(*j);e!=nil{return 0,e};return maxDelay(plan.delay,time.Duration(s.cfg.PollSeconds)*time.Second),nil
 case "reserved":if plan.Reservation==""{return 0,fmt.Errorf("missing reservation identifier")}
 default:return 0,fmt.Errorf("unknown plan state %q",plan.State)}
 var missing int64;seen:=map[string]bool{}
 for _,h:=range plan.Missing{loc,ok:=files[h];if !ok||seen[h]{return 0,fmt.Errorf("invalid missing list")};seen[h]=true;missing+=loc.entry.Size}
 if j.Status.Reused==nil{j.Status.Reused=num(total-missing)}
 j.Status.Confirmed=num(total-*j.Status.Reused-missing);j.Status.Remaining=num(missing);j.Status.State="transferring";if e=s.persist(*j);e!=nil{return 0,e}
 for _,h:=range plan.Missing{loc:=files[h];if e=s.transfer(ctx,id,plan.Reservation,loc);e!=nil{return 0,e};missing-=loc.entry.Size;j.Status.Remaining=num(missing);j.Status.Confirmed=num(total-*j.Status.Reused-missing);if e=s.persist(*j);e!=nil{return 0,e}}
 if e=s.api(ctx,"PUT",id+"/completion",strings.NewReader("{}"),0,"",nil);e!=nil{return 0,e}
 j.Status.State="completed";return 0,s.persist(*j)
}
func maxDelay(a,b time.Duration)time.Duration{if a>b{return a};return b}
func(s *Service)run(j Job){
 failures:=0
 for s.ctx.Err()==nil{
 select{case s.slots<-struct{}{}:case <-s.ctx.Done():return}
 delay,e:=s.step(&j);<-s.slots
 if s.ctx.Err()!=nil{return}
 if e==nil{failures=0;if j.Status.State=="completed"{return}}else{
 failures++;retry:=true;var re *remoteError;var p *Problem
 if errors.As(e,&re){retry=re.status>=500||re.status==429||re.status==408||(re.status==409&&!strings.HasSuffix(re.op,"/manifest"));delay=re.after}
 if errors.As(e,&p){retry=p.Retryable}
 if !retry||failures>=5{if p==nil{p=&Problem{"collection_failed",e.Error(),retry,"",""}};j.Status.State="failed";j.Status.Err=p;if err:=s.persist(j);err!=nil{log.Printf("persist failure %s: %v",j.Status.ID,err)};return}
 delay=maxDelay(delay,time.Second*time.Duration(1<<uint(failures-1)))
 }
 if !sleep(s.ctx,delay){return}
 }
}
