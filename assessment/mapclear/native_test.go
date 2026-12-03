/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

// Package mapclear is an independent, bounded semantic oracle, not an eligibility implementation.
package mapclear

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type nativeCase struct{ name, decl, setup, loop, replacement, observe, before, after string }

func TestNativeBoundary(t *testing.T) {
	cases := []nativeCase{
		{name: "string-control", setup: `m:=map[string]int{"a":1,"b":2}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "nil-control", setup: `var m map[int]int`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(m==nil,len(m))`, before: "true 0", after: "true 0"},
		{name: "empty-control", setup: `m:=map[int]int{}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(m==nil,len(m))`, before: "false 0", after: "false 0"},
		{name: "alias-control", setup: `m:=map[int]int{1:2}; alias:=m`, loop: `for k:=range m { delete(alias,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),len(alias))`, before: "0 0", after: "0 0"},
		{name: "field-control", setup: `s:=struct{m map[int]int}{map[int]int{1:2}}`, loop: `for k:=range s.m { delete(s.m,k) }`, replacement: `clear(s.m)`, observe: `fmt.Println(len(s.m))`, before: "0", after: "0"},
		{name: "pointer-to-map-control", setup: `m:=map[int]int{1:2}; p:=&m`, loop: `for k:=range *p { delete(*p,k) }`, replacement: `clear(*p)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "map-index-control", setup: `outer:=map[int]map[int]int{0:{1:2}}`, loop: `for k:=range outer[0] { delete(outer[0],k) }`, replacement: `clear(outer[0])`, observe: `fmt.Println(len(outer[0]))`, before: "0", after: "0"},
		{name: "blank-value-control", setup: `m:=map[int]int{1:2}`, loop: `for k,_:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "pointer-nan-control", setup: `n:=math.NaN(); m:=map[*float64]int{&n:2}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "composite-safe-control", setup: `m:=map[struct{S string; A [2]int}]int{{S:"x",A:[2]int{1,2}}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "named-map-control", decl: `type M map[string]int`, setup: `m:=M{"x":1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "finite-float-control", setup: `m:=map[float64]int{1.5:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "zero-array-control", setup: `m:=map[[0]float64]int{{}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
		{name: "panicking-key", setup: `m:=map[int]int{1:1}; key:=func(int)int{panic("key")};_ = key;defer func(){fmt.Println(recover(),len(m))}()`, loop: `for k:=range m { delete(m,key(k)) }`, replacement: `clear(m)`, observe: `fmt.Println("done")`, before: "key 1", after: "done\n<nil> 0"},
		{name: "wrong-map", setup: `m:=map[int]int{1:10}; other:=map[int]int{1:20,2:30}`, loop: `for k:=range m { delete(other,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),len(other))`, before: "1 1", after: "0 2"},
		{name: "wrong-key", setup: `m:=map[int]int{1:10,2:20}`, loop: `for k:=range m { delete(m,k+10) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "2", after: "0"},
		{name: "range-value", setup: `m:=map[int]int{1:10}`, loop: `for _,v:=range m { delete(m,v) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "keyless", setup: `m:=map[int]int{1:10}`, loop: `for range m { delete(m,99) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "shadow-delete", setup: `m:=map[int]int{1:10}; n:=0; delete:=func(map[int]int,int){n++}; _=delete`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),n)`, before: "1 1", after: "0 0"},
		{name: "shadow-clear", setup: `m:=map[int]int{1:10}; n:=0; clear:=func(map[int]int){n++}; _=clear`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),n)`, before: "0 0", after: "1 1"},
		{name: "package-shadow-clear", decl: `var n int; func clear(map[int]int){n++}`, setup: `m:=map[int]int{1:10}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),n)`, before: "0 0", after: "1 1"},
		{name: "assigned-key", setup: `m:=map[int]int{7:10}; k:=99`, loop: `for k=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),k)`, before: "0 7", after: "0 99"},
		{name: "assigned-value", setup: `m:=map[int]int{7:10}; k,v:=99,98`, loop: `for k,v=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),k,v)`, before: "0 7 10", after: "0 99 98"},
		{name: "assigned-address-effects", setup: `m:=map[int]int{7:10}; k,n:=99,0; slot:=func()*int{n++;return &k}; _=slot`, loop: `for *slot()=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m),k,n)`, before: "0 7 1", after: "0 99 0"},
		{name: "repeated-call", setup: `m:=map[int]int{7:10,8:11}; n:=0; get:=func()map[int]int{n++;return m}`, loop: `for k:=range get() { delete(get(),k) }`, replacement: `clear(get())`, observe: `fmt.Println(len(m),n)`, before: "0 3", after: "0 1"},
		{name: "changing-call-result", setup: `m:=map[int]int{7:10}; other:=map[int]int{7:20}; n:=0; get:=func()map[int]int{n++;if n==1{return m};return other}`, loop: `for k:=range get() { delete(get(),k) }`, replacement: `clear(get())`, observe: `fmt.Println(len(m),len(other),n)`, before: "1 0 2", after: "0 1 1"},
		{name: "empty-skips-delete-argument", setup: `m:=map[int]int{}; n:=0; get:=func()map[int]int{n++;return m}; _=get`, loop: `for k:=range m { delete(get(),k) }`, replacement: `clear(m)`, observe: `fmt.Println(n)`, before: "0", after: "0"},
		{name: "slice-range", setup: `m:=map[int]int{0:10,1:20}; s:=[]int{4,5}`, loop: `for k:=range s { delete(m,k) }`, replacement: `clear(s)`, observe: `fmt.Println(len(m),s)`, before: "0 [4 5]", after: "2 [0 0]"},
		{name: "nan-float", setup: `m:=map[float64]int{math.NaN():1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-complex", setup: `m:=map[complex128]int{complex(math.NaN(),0):1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-array", setup: `m:=map[[1]float64]int{{math.NaN()}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-struct", setup: `m:=map[struct{F float64}]int{{math.NaN()}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-interface", setup: `m:=map[any]int{math.NaN():1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-interface-composite", setup: `m:=map[any]int{[1]float64{math.NaN()}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-nested-interface", setup: `m:=map[struct{I any}]int{{math.NaN()}:1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "nan-named", decl: `type F float64`, setup: `m:=map[F]int{F(math.NaN()):1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "generic-comparable-nan", decl: `func wipe[K comparable](m map[K]int) { BODY }`, setup: `m:=map[float64]int{math.NaN():1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "1", after: "0"},
		{name: "generic-string-control", decl: `func wipe[K ~string](m map[K]int) { BODY }`, setup: `m:=map[string]int{"x":1}`, loop: `for k:=range m { delete(m,k) }`, replacement: `clear(m)`, observe: `fmt.Println(len(m))`, before: "0", after: "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i, body := range []string{c.loop, c.replacement} {
				decl := c.decl
				if strings.Contains(decl, "BODY") {
					decl = strings.ReplaceAll(decl, "BODY", body)
					body = "wipe(m)"
				}
				src := "package main\nimport (\"fmt\";\"math\")\nvar _=math.NaN\n" + decl + "\nfunc main(){" + c.setup + ";" + body + ";" + c.observe + "}\n"
				got, err := runNative(t, src, "1.21", false)
				want := c.before
				if i == 1 {
					want = c.after
				}
				if err != nil || got != want {
					t.Fatalf("variant %d got %q (%v), want %q\n%s", i, got, err, want, src)
				}
			}
			t.Logf("before=%q after=%q equivalent=%v", c.before, c.after, c.before == c.after)
		})
	}
}

func runNative(t *testing.T, src, version string, compileOnly bool) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, data := range map[string]string{"go.mod": "module example.com/oracle\n\ngo " + version + "\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{"run", "."}
	if compileOnly {
		args = []string{"build", "."}
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestNativeCompileBoundary(t *testing.T) {
	for _, c := range []struct{ name, version, before, after, diagnostic string }{
		{"pre121", "1.20", `func main(){m:=map[int]int{1:2};for k:=range m{delete(m,k)}}`, `func main(){m:=map[int]int{1:2};clear(m)}`, "requires go1.21"},
		{"pre121-new-toolchain", "1.20\n\ntoolchain go1.27.4", `func main(){m:=map[int]int{1:2};for k:=range m{delete(m,k)}}`, `func main(){m:=map[int]int{1:2};clear(m)}`, "requires go1.21"},
		{"integer-range", "1.22", `func main(){m:=map[int]int{0:2};for k:=range 1{delete(m,k)}}`, `func main(){m:=map[int]int{0:2};_ = m;clear(1)}`, "cannot clear"},
		{"clear-not-callable", "1.21", `func main(){clear:=1;_ = clear;m:=map[int]int{1:2};for k:=range m{delete(m,k)}}`, `func main(){clear:=1;_ = clear;m:=map[int]int{1:2};clear(m)}`, "cannot call"},
		{"removed-map-use", "1.21", `func main(){m:=map[int]int{1:2};other:=map[int]int{};for k:=range m{delete(other,k)}}`, `func main(){m:=map[int]int{1:2};other:=map[int]int{};clear(m)}`, "declared and not used"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if out, err := runNative(t, "package main\n"+c.before, c.version, true); err != nil {
				t.Fatalf("original: %s (%v)", out, err)
			}
			out, err := runNative(t, "package main\n"+c.after, c.version, true)
			if err == nil || !strings.Contains(out, c.diagnostic) {
				t.Fatalf("replacement: %s (%v)", out, err)
			}
			t.Log(fmt.Sprintf("original compiles; replacement: %s", out))
		})
	}
}

func TestFileVersionControl(t *testing.T) {
	src := "//go:build go1.21\n\npackage main\nfunc main(){m:=map[int]int{1:2};clear(m)}"
	if out, err := runNative(t, src, "1.20", true); err != nil {
		t.Fatalf("go1.21 file constraint: %s (%v)", out, err)
	}
	t.Log("go1.20 module + //go:build go1.21 file compiles clear with current toolchain")
}
