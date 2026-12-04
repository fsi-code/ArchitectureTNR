package main

import (
 "crypto/rand"
 "encoding/hex"
 "errors"
 "fmt"
 "slices"
 "strings"
 "time"
)

var motors=[]string{"CSV","GBISML","CRE"}
var environments=[]string{"Dev1","Dev2","Dev3","Hom1","Hom2","Hom3","Test1","Test2","Test3","Test4"}
type Command struct {
 Mode string `json:"mode"`
 Campaign string `json:"campaign"`
 Iteration string `json:"iteration"`
 Label string `json:"label"`
 Reference string `json:"reference_env"`
 Candidate string `json:"candidate_env"`
 Motors []string `json:"comparators"`
 Sequential bool `json:"sequential"`
}
type Task struct {
 ID string `json:"id"`
 Motor string `json:"motor"`
 State string `json:"state"`
 Verdict string `json:"verdict,omitempty"`
 Note string `json:"note,omitempty"`
}
type Run struct{
 ID string `json:"id"`
 Command
 Created time.Time `json:"created"`
 Phase string `json:"state"`
 Note string `json:"note,omitempty"`
 Tasks []Task `json:"tasks"`
 CampaignID string `json:"campaign_id,omitempty"`
 IterationID string `json:"iteration_id,omitempty"`
 Finished time.Time `json:"finished_at,omitempty"`
 Purged bool `json:"inputs_purged"`
 Key string `json:"key"`
}
type Entry struct {Path string `json:"path"`;Size int64 `json:"size_bytes"`; Hash string `json:"sha256"`}
type Side struct {Env string `json:"environment"`; Files []Entry `json:"files"`}
type Manifest struct {Run string `json:"run_id"`;Ref Side `json:"reference"`;Candidate Side `json:"candidate"`}
type Ingestion struct {Manifest Manifest; Reservation string; Until time.Time; Complete bool}
type Campaign struct{ ID string `json:"id"`; Name string `json:"name"`; Iterations map[string]string `json:"iterations"` }
type Database struct {Campaigns map[string]*Campaign; Version int; Runs []Run; Inputs map[string]*Ingestion}
func id()string{var b [16]byte;if _,err:=rand.Read(b[:]);err!=nil{panic(err)};return hex.EncodeToString(b[:])}
func(c *Command)normalize()error{
 c.Campaign=strings.TrimSpace(c.Campaign);c.Iteration=strings.TrimSpace(c.Iteration);c.Label=strings.TrimSpace(c.Label)
 if len(c.Campaign)>160||len(c.Iteration)>160||len(c.Label)>160{return errors.New("Libellé trop long")}
 switch c.Mode{
 case "release":if c.Campaign==""||c.Iteration==""{return errors.New("Campagne et itération requises")};c.Reference="Test3";c.Candidate="Test4";c.Motors=slices.Clone(motors)
 case "adhoc":if !slices.Contains(environments,c.Reference)||!slices.Contains(environments,c.Candidate)||c.Reference==c.Candidate{return errors.New("Choisir deux environnements distincts du catalogue")};c.Campaign="";c.Iteration=""
 default:return errors.New("Mode inconnu")}
 if len(c.Motors)==0{return errors.New("Sélectionner un moteur")}
 seen:=map[string]bool{}
 for _,m:=range c.Motors{if !slices.Contains(motors,m)||seen[m]{return fmt.Errorf("Moteur invalide : %s",m)};seen[m]=true}
 return nil
}
func(d *Database)find(key string)*Run{for i:=range d.Runs{if d.Runs[i].ID==key{return &d.Runs[i]}};return nil}
func(r *Run)rollup(){
 done,failed:=0,0
 for _,t:=range r.Tasks{switch t.State{case "completed":done++;case "failed":done++;failed++}}
 if done==len(r.Tasks){r.Finished=time.Now().UTC()}
 if done<len(r.Tasks){r.Phase="processing"}else if failed>0{r.Phase="failed"}else{r.Phase="completed"}
}
