package main
import("crypto/sha256";"encoding/hex";"errors";"fmt";"io";"io/fs";"net/http";"os";"path";"path/filepath";"reflect";"sort";"strings";"syscall";"time")
func isID(v string)bool{_,e:=hex.DecodeString(v);return e==nil&&len(v)==32}
func hashes(m Manifest)map[string]int64{out:=map[string]int64{};for _,s:=range []Side{m.Ref,m.Candidate}{for _,f:=range s.Files{out[f.Hash]=f.Size}};return out}
func validateManifest(m Manifest,r *Run)error{
 if m.Run!=r.ID||m.Ref.Env!=r.Reference||m.Candidate.Env!=r.Candidate{return fail(422,"Environnements ou identifiant incohérents")}
 known:=map[string]int64{};var total int64
 for _,s:=range []Side{m.Ref,m.Candidate}{paths:=map[string]bool{}
 for _,f:=range s.Files{b,e:=hex.DecodeString(f.Hash);if !fs.ValidPath(f.Path)||f.Path=="."||strings.ContainsRune(f.Path,0)||e!=nil||len(b)!=32||strings.ToLower(f.Hash)!=f.Hash||f.Size<0||paths[f.Path]{return fail(422,"Entrée de manifeste invalide")}
 if n,ok:=known[f.Hash];ok{if n!=f.Size{return fail(422,"Tailles incohérentes")}}else{if f.Size>(1<<63-1)-total{return fail(422,"Volume trop grand")};total+=f.Size};known[f.Hash]=f.Size;paths[f.Path]=true}
 for p:=range paths{for d:=path.Dir(p);d!=".";d=path.Dir(d){if paths[d]{return fail(422,"Conflit entre fichier et répertoire")}}}}
 return nil
}
func(a *App)obj(h string)string{return filepath.Join(a.s.root,"objects",h)}
func(a *App)missing(m Manifest)([]string,int64,error){var total int64;out:=[]string{};for h,n:=range hashes(m){st,e:=os.Stat(a.obj(h));if errors.Is(e,os.ErrNotExist){out=append(out,h);total+=n}else if e!=nil{return nil,0,e}else if st.Size()!=n{return nil,0,fmt.Errorf("objet incohérent %s",h)}};sort.Strings(out);return out,total,nil}
func(a *App)manifest(w http.ResponseWriter,r *http.Request)error{
 var m Manifest;if e:=decode(w,r,&m,32<<20);e!=nil{return e}
 id:=r.PathValue("id");a.disk.Lock();defer a.disk.Unlock()
 for _,s:=range []*Side{&m.Ref,&m.Candidate}{sort.Slice(s.Files,func(i,j int)bool{return s.Files[i].Path<s.Files[j].Path})}
 status:=201;e:=a.s.change(func(d *Database)error{v:=d.find(id);if v==nil{return fail(404,"Collecte inconnue")};if e:=validateManifest(m,v);e!=nil{return e};if old:=d.Inputs[id];old!=nil{if !reflect.DeepEqual(old.Manifest,m){return fail(409,"Inventaire différent")};status=200;return nil};if v.Phase!="collecting"{return fail(409,"Collecte fermée")};d.Inputs[id]=&Ingestion{Manifest:m};return nil})
 if e!=nil{return e};return a.writePlan(w,id,status)
}
func(a *App)plan(w http.ResponseWriter,r *http.Request)error{a.disk.Lock();defer a.disk.Unlock();return a.writePlan(w,r.PathValue("id"),200)}
func(a *App)writePlan(w http.ResponseWriter,k string,status int)error{
 var out map[string]any
 e:=a.s.change(func(d *Database)error{
 in:=d.Inputs[k];if in==nil{return fail(404,"Manifeste inconnu")}
 out=map[string]any{"state":"completed","missing":[]string{},"required_bytes":0,"shortfall_bytes":0,"available_bytes":0,"reservation_id":nil,"expires_at":nil}
 if in.Complete{return nil};run:=d.find(k);if run.Phase=="failed"{return fail(409,"Collecte terminée en erreur")}
 var st syscall.Statfs_t;if e:=syscall.Statfs(a.s.root,&st);e!=nil{return e}
 free:=int64(st.Bavail)*int64(st.Bsize)-a.c.Margin
 now:=time.Now().UTC()
 for key,other:=range d.Inputs{if key!=k&&!other.Complete&&other.Until.After(now){_,n,e:=a.missing(other.Manifest);if e!=nil{return e};free-=n;if free<0{free=0}}}
 if free<0{free=0};missing,need,e:=a.missing(in.Manifest);if e!=nil{return e}
 out["required_bytes"]=need;out["available_bytes"]=free
 if need>free{in.Reservation="";in.Until=time.Time{};out["state"]="waiting_for_space";out["shortfall_bytes"]=need-free;run.Phase="waiting_for_space";run.Note=fmt.Sprintf("%d octets manquants",need-free);return nil}
 if !in.Until.After(now)||in.Reservation==""{in.Reservation=id()};in.Until=now.Add(30*time.Minute)
 out["state"]="reserved";out["reservation_id"]=in.Reservation;out["expires_at"]=in.Until;out["missing"]=missing;run.Phase="collecting";run.Note="";return nil
 });if e!=nil{return e};reply(w,status,out);return nil
}
func(a *App)blob(w http.ResponseWriter,r *http.Request)error{
 a.disk.Lock();defer a.disk.Unlock();d:=a.s.view();in:=d.Inputs[r.PathValue("id")];if in==nil{return fail(404,"Collecte inconnue")}
 h:=r.PathValue("hash");n,ok:=hashes(in.Manifest)[h];if !ok{return fail(409,"Empreinte hors manifeste")}
 if _,e:=os.Stat(a.obj(h));e==nil{w.WriteHeader(204);return nil}
 if in.Complete||!in.Until.After(time.Now())||in.Reservation==""||r.Header.Get("X-Reservation-Id")!=in.Reservation{return fail(409,"Réservation expirée")}
 if r.ContentLength!=n{return fail(422,"Taille incorrecte")}
 f,e:=os.CreateTemp(filepath.Join(a.s.root,"tmp"),"blob-");if e!=nil{return e};defer os.Remove(f.Name());defer f.Close()
 sum:=sha256.New();written,e:=io.CopyN(io.MultiWriter(f,sum),r.Body,n);if e!=nil||written!=n||hex.EncodeToString(sum.Sum(nil))!=h{return fail(422,"Contenu incomplet ou empreinte différente")}
 if e=f.Chmod(0440);e!=nil{return e};if e=f.Sync();e!=nil{return e};if e=os.Rename(f.Name(),a.obj(h));e!=nil{return e};if e=syncDir(filepath.Dir(a.obj(h)));e!=nil{return e};w.WriteHeader(201);return nil
}
func(a *App)complete(w http.ResponseWriter,r *http.Request)error{
 a.disk.Lock();defer a.disk.Unlock();k:=r.PathValue("id");d:=a.s.view();in:=d.Inputs[k];if in==nil{return fail(404,"Collecte inconnue")};if in.Complete{w.WriteHeader(204);return nil}
 missing,_,e:=a.missing(in.Manifest);if e!=nil{return e};if len(missing)>0{return fail(409,"Entrées manquantes")}
 base:=filepath.Join(a.s.root,"runs",k);for name,s:=range map[string]Side{"ref":in.Manifest.Ref,"candidat":in.Manifest.Candidate}{
 dir:=filepath.Join(base,name);if e=os.MkdirAll(dir,0750);e!=nil{return e}
 for _,f:=range s.Files{dest:=filepath.Join(dir,f.Path);if e=os.MkdirAll(filepath.Dir(dest),0750);e!=nil{return e};if e=os.Link(a.obj(f.Hash),dest);e!=nil&&!errors.Is(e,os.ErrExist){return e}}}
 e=a.s.change(func(d *Database)error{v:=d.find(k);if v.Phase=="failed"{return fail(409,"Collecte en erreur")};d.Inputs[k].Complete=true;d.Inputs[k].Reservation="";v.Phase="queued";v.Note="";for i:=range v.Tasks{v.Tasks[i].State="queued"};return nil})
 if e!=nil{return e};w.WriteHeader(204);return nil
}
func(a *App)purge(w http.ResponseWriter,r *http.Request)error{
 if e:=a.purgeInputs(r.PathValue("id"));e!=nil{return e};w.WriteHeader(204);return nil
}
func(a *App)purgeInputs(k string)error{
 a.disk.Lock();defer a.disk.Unlock();e:=a.s.change(func(d *Database)error{run:=d.find(k);if run==nil{return fail(404,"Run inconnu")};if run.Phase!="failed"&&run.Phase!="completed"{return fail(409,"Run actif")};delete(d.Inputs,k);run.Purged=true;return nil});if e!=nil{return e}
 if e=os.RemoveAll(filepath.Join(a.s.root,"runs",k));e!=nil{return e};d:=a.s.view();keep:=map[string]bool{};for _,in:=range d.Inputs{for h:=range hashes(in.Manifest){keep[h]=true}}
 objects,e:=os.ReadDir(filepath.Join(a.s.root,"objects"));if e!=nil{return e};for _,o:=range objects{if !keep[o.Name()]{if e=os.Remove(a.obj(o.Name()));e!=nil{return e}}};return nil
}
