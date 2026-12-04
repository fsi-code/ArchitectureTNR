package main
import "time"

type Environment struct {
 Host string `json:"host"`
 Root string `json:"root"`
 Scopes map[string][]string `json:"scopes"`
}
type Config struct {
 Listen string `json:"listen"`
 Orchestrator string `json:"orchestrator"`
 StateDir string `json:"state_dir"`
 Cert string `json:"tls_cert"`
 Key string `json:"tls_key"`
 Workers int `json:"workers"`
 PollSeconds int `json:"poll_seconds"`
 TimeoutSeconds int `json:"operation_timeout_seconds"`
 Environments map[string]Environment `json:"environments"`
}
type Command struct {
 Run string `json:"run_id"`
 Ref string `json:"reference_env"`
 Candidate string `json:"candidate_env"`
 Comparators []string `json:"comparators"`
}
type Entry struct { Path string `json:"path"`; Size int64 `json:"size_bytes"`; Hash string `json:"sha256"` }
type Side struct { Env string `json:"environment"`; Files []Entry `json:"files"` }
type Manifest struct {Run string `json:"run_id"`; Ref Side `json:"reference"`; Candidate Side `json:"candidate"` }
type Problem struct {Code string `json:"code"`; Message string `json:"message"`; Retryable bool `json:"retryable"`; Side string `json:"side,omitempty"`; Path string `json:"path,omitempty"`}
func(p *Problem) Error() string {return p.Message}
type Status struct {
 ID string `json:"collection_id"`
 Run string `json:"run_id"`
 State string `json:"state"`
 Files *int64 `json:"files_in_manifest"`
 Unique *int64 `json:"unique_bytes"`
 Reused *int64 `json:"reused_bytes"`
 Confirmed *int64 `json:"confirmed_bytes"`
 Remaining *int64 `json:"remaining_bytes"`
 Err *Problem `json:"error"`
}
type Job struct { Registered bool; Status Status; Command Command; Manifest *Manifest }
type Plan struct { delay time.Duration; State string `json:"state"`; Reservation string `json:"reservation_id"`; Missing []string `json:"missing"` }
func num(n int64)*int64{return &n}
