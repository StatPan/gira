package main
import("fmt";"os";"path/filepath")
func main(){
  // create structure: /tmp/claude-.../rt/real/sub
  base, _ := os.MkdirTemp("", "rt")
  os.MkdirAll(filepath.Join(base,"work","other","sub"),0o700)
  os.MkdirAll(filepath.Join(base,"workdir"),0o700)
  // link /base/work/link -> /base/work/other/sub ; use base/work/link/..
  work := filepath.Join(base,"work")
  os.Symlink(filepath.Join(work,"other","sub"), filepath.Join(work,"link"))
  p := work + "/link/.."
  r, err := filepath.EvalSymlinks(p)
  fmt.Println("EvalSymlinks link/..:", r, err)
  r2, err2 := filepath.EvalSymlinks(work+"/missing/..")
  fmt.Println("EvalSymlinks missing/..:", r2, err2)
  _ = base
}
