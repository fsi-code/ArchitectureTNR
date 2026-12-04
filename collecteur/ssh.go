package main

import (
 "bufio"
 "context"
 "fmt"
 "io"
 "os/exec"
 "path"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "unicode/utf8"
)

var hashRE=regexp.MustCompile("^[0-9a-f]{64}$")
func quote(s string) string { return "'"+strings.ReplaceAll(s,"'","'\"'\"'")+"'" }
func relative(s string) bool {return utf8.ValidString(s) && s!="" && s!="." && path.Clean(s)==s && !path.IsAbs(s) && s!=".." && !strings.HasPrefix(s,"../") && !strings.ContainsRune(s,0)}
// Paths passed as positional shell arguments. GNU find ignores symlinks by default.
// pipefail propagates errors in find, hashing and metadata collection.
const inventoryScript = `set -euo pipefail
export LC_ALL=C
cd -P -- "$1"; shift
for scope do
  if [[ "$scope" == "." ]]; then start=.; else start="./$scope"; fi
  [[ -d "$start" && "$(realpath -e -- "$start")" == "$(pwd -P)${start#.}" ]]
  find -P "$start" -type f -print0 | while IFS= read -r -d '' f; do
    size=$(stat -c %s -- "$f")
    digest=$(sha256sum < "$f")
    printf '%s\0%s\0%s\0' "${f#./}" "$size" "${digest%% *}"
  done
done`
const readScript = `set -euo pipefail
cd -P -- "$1"
f="./$2"
[[ -f "$f" && ! -L "$f" && "$(realpath -e -- "$f")" == "$(pwd -P)/$2" ]]
exec cat -- "$f"`

type Sources interface {
 List(context.Context,Environment,[]string)([]Entry,error)
 Open(context.Context,Environment,string)(io.ReadCloser,error)
}
type SSH struct{}
func remote(ctx context.Context, env Environment, script string,args ...string)*exec.Cmd{
 parts:=[]string{"bash","-c",quote(script),"tnr",quote(env.Root)}
 for _,a:=range args{parts=append(parts,quote(a))}
 return exec.CommandContext(ctx,"ssh","-T","-o","BatchMode=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=15","-o","ServerAliveInterval=20","-o","ServerAliveCountMax=3","--",env.Host,strings.Join(parts," "))
}
func(SSH) List(ctx context.Context,env Environment,scopes []string)([]Entry,error){
 cmd:=remote(ctx,env,inventoryScript,scopes...)
 out,err:=cmd.StdoutPipe();if err!=nil{return nil,err}
 if err=cmd.Start();err!=nil{return nil,err}
 defer func(){out.Close();if cmd.ProcessState==nil{cmd.Process.Kill();cmd.Wait()}}()
 scan:=bufio.NewScanner(out);scan.Buffer(make([]byte,4096),1<<20)
 scan.Split(func(b []byte,eof bool)(int,[]byte,error){for i,c:=range b{if c==0{return i+1,b[:i],nil}};if eof&&len(b)>0{return 0,nil,io.ErrUnexpectedEOF};return 0,nil,nil})
 files:=make(map[string]Entry)
 for scan.Scan(){
  name:=scan.Text();if !relative(name)||!scan.Scan(){return nil,fmt.Errorf("invalid inventory path or truncated size")}
  size,e:=strconv.ParseInt(scan.Text(),10,64);if e!=nil||size<0||!scan.Scan()||!hashRE.MatchString(scan.Text()){return nil,fmt.Errorf("invalid inventory metadata")}
  entry:=Entry{name,size,scan.Text()};if old,ok:=files[name];ok&&old!=entry{return nil,fmt.Errorf("file changed while inventorying %q",name)};files[name]=entry
 }
 if err=scan.Err();err!=nil{return nil,err};if err=cmd.Wait();err!=nil{return nil,fmt.Errorf("SSH inventory %s: %w",env.Host,err)}
 entries:=make([]Entry,0,len(files));for _,e:=range files{entries=append(entries,e)};sort.Slice(entries,func(i,j int)bool{return entries[i].Path<entries[j].Path});return entries,nil
}
type sshReader struct{io.ReadCloser;cmd *exec.Cmd}
func(r *sshReader)Close()error{r.ReadCloser.Close();return r.cmd.Wait()}
func(SSH) Open(ctx context.Context,env Environment,name string)(io.ReadCloser,error){
 if !relative(name){return nil,fmt.Errorf("invalid relative path")}
 cmd:=remote(ctx,env,readScript,name);out,err:=cmd.StdoutPipe();if err!=nil{return nil,err};if err=cmd.Start();err!=nil{return nil,err};return &sshReader{out,cmd},nil
}
