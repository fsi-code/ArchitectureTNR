package main

import(
 "encoding/json"
 "fmt"
 "os"
 "path/filepath"
 "sync"
 "syscall"
)

type Store struct{ mu sync.Mutex; dir string; lock *os.File; jobs map[string]Job }
func openStore(dir string)(*Store,error){
 if err:=os.MkdirAll(dir,0700);err!=nil{return nil,err}
 f,err:=os.OpenFile(filepath.Join(dir,"collector.lock"),os.O_CREATE|os.O_RDWR,0600);if err!=nil{return nil,err}
 if err=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);err!=nil{f.Close();return nil,fmt.Errorf("state directory already in use: %w",err)}
 s:=&Store{dir:dir,lock:f,jobs:map[string]Job{}}
 paths,err:=filepath.Glob(filepath.Join(dir,"*.json"));if err!=nil{return nil,err}
 for _,p:=range paths{data,e:=os.ReadFile(p);if e!=nil{return nil,e};var j Job;if e=json.Unmarshal(data,&j);e!=nil{return nil,fmt.Errorf("%s: %w",p,e)};if !idRE.MatchString(j.Status.ID)||filepath.Base(p)!=j.Status.ID+".json"{return nil,fmt.Errorf("invalid job in %s",p)};s.jobs[j.Status.ID]=j}
 return s,nil
}
// The caller holds mu. Publish only after syncing the file and directory.
func(s *Store) save(j Job)error{
 f,e:=os.CreateTemp(s.dir,".pending-");if e!=nil{return e};defer os.Remove(f.Name())
 e=json.NewEncoder(f).Encode(j);if e==nil{e=f.Sync()};ce:=f.Close();if e==nil{e=ce};if e!=nil{return e}
 if e=os.Rename(f.Name(),filepath.Join(s.dir,j.Status.ID+".json"));e!=nil{return e}
 d,e:=os.Open(s.dir);if e!=nil{return e};defer d.Close();if e=d.Sync();e!=nil{return e}
 s.jobs[j.Status.ID]=j;return nil
}
func(s *Store)get(id string)(Job,bool){s.mu.Lock();defer s.mu.Unlock();j,ok:=s.jobs[id];return j,ok}
func(s *Store)update(j Job)error{s.mu.Lock();defer s.mu.Unlock();return s.save(j)}
