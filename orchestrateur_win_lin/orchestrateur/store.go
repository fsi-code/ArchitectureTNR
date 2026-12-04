package main
import("encoding/json";"errors";"os";"path/filepath";"sync")
type Store struct{mu sync.Mutex;root string;data Database;lock *os.File}
func openStore(root string)(*Store,error){
 root,e:=filepath.Abs(root);if e!=nil{return nil,e}
 for _,dir:=range []string{"objects","runs","reports","tmp"}{if e=os.MkdirAll(filepath.Join(root,dir),0700);e!=nil{return nil,e}}
 f,e:=lockState(filepath.Join(root,"lock"));if e!=nil{return nil,e}
 s:=&Store{root:root,lock:f,data:Database{Version:1,Runs:[]Run{},Inputs:map[string]*Ingestion{}}}
 b,e:=os.ReadFile(filepath.Join(root,"state.json"));if e==nil{e=json.Unmarshal(b,&s.data)}else if errors.Is(e,os.ErrNotExist){e=nil}
 if e!=nil||s.data.Version!=1||s.data.Inputs==nil{f.Close();return nil,errors.New("État illisible ou version inconnue")}
 return s,nil
}
func atomicWrite(path string,b []byte)error{
 dir:=filepath.Dir(path);f,e:=os.CreateTemp(dir,".write-");if e!=nil{return e};defer os.Remove(f.Name())
 if _,e=f.Write(b);e==nil{e=f.Sync()};ce:=f.Close();if e==nil{e=ce};if e!=nil{return e}
 return publishState(f.Name(),path)
}
// Changes are invisible to readers until the new snapshot is durable.
func(s *Store)change(fn func(*Database)error)error{
 s.mu.Lock();defer s.mu.Unlock()
 b,e:=json.Marshal(s.data);if e!=nil{return e};var next Database
 if e=json.Unmarshal(b,&next);e!=nil{return e};if e=fn(&next);e!=nil{return e}
 b,e=json.Marshal(next);if e!=nil{return e};if e=atomicWrite(filepath.Join(s.root,"state.json"),b);e!=nil{return e}
 s.data=next;return nil
}
// Committed snapshots are immutable.
func(s *Store)view()Database{s.mu.Lock();defer s.mu.Unlock();return s.data}
