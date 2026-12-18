package sweeptest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// DockerStandInOutput is the text the stand-in prints for docker system df.
const DockerStandInOutput = "{\"Type\":\"Images\",\"Size\":\"1.5kB\"}\n" +
	"{\"Type\":\"Containers\",\"Size\":\"1B\"}\n" +
	"{\"Type\":\"Local Volumes\",\"Size\":\"0B\"}\n" +
	"{\"Type\":\"Build Cache\",\"Size\":\"2MB\"}\n"

// DockerStandIn is a directory from the testing package. Its docker answers
// system df and nothing else. On Windows the program is docker.exe, because
// CreateProcess does not run a batch file. The executable is compiled once;
// each call writes that same program into a new directory the testing
// package removes.
func DockerStandIn(t *testing.T) string {
	t.Helper()
	dockerStandInOnce.Do(func() {
		dockerStandInProg, dockerStandInErr = dockerProgram(t)
	})
	if dockerStandInErr != nil {
		t.Fatal(dockerStandInErr)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, dockerStandInProg.name), dockerStandInProg.bytes, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

type dockerProg struct {
	name  string
	bytes []byte
}

var (
	dockerStandInOnce sync.Once
	dockerStandInProg dockerProg
	dockerStandInErr  error
)

func dockerProgram(t *testing.T) (dockerProg, error) {
	if runtime.GOOS == "windows" {
		bin, err := compileDockerExe(t)
		if err != nil {
			return dockerProg{}, err
		}
		return dockerProg{name: "docker.exe", bytes: bin}, nil
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1\" != system ] || [ \"$2\" != df ]; then\n" +
		"\techo refusing >&2\n" +
		"\texit 2\n" +
		"fi\n" +
		"printf '%s' '" + DockerStandInOutput + "'\n"
	return dockerProg{name: "docker", bytes: []byte(script)}, nil
}

func compileDockerExe(t *testing.T) ([]byte, error) {
	src := t.TempDir()
	program := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n" +
		"\tif len(os.Args) != 5 || os.Args[1] != \"system\" || os.Args[2] != \"df\" || os.Args[3] != \"--format\" || os.Args[4] != \"{{json .}}\" {\n" +
		"\t\tfmt.Fprintf(os.Stderr, \"refusing %q\\n\", os.Args[1:])\n" +
		"\t\tos.Exit(2)\n" +
		"\t}\n" +
		"\tfmt.Print(" + strconv.Quote(DockerStandInOutput) + ")\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(program), 0o644); err != nil {
		return nil, err
	}
	mod := "module stubdocker\n\ngo " + goModVersion(runtime.Version()) + "\n"
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte(mod), 0o644); err != nil {
		return nil, err
	}
	out := filepath.Join(t.TempDir(), "docker.exe")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = src
	if msg, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build docker stand-in: %w\n%s", err, msg)
	}
	return os.ReadFile(out)
}

// goModVersion is the go line of the stand-in's go.mod. A toolchain suffix
// is not a version that line accepts.
func goModVersion(v string) string {
	v = strings.TrimPrefix(v, "go")
	i := 0
	for i < len(v) && (v[i] == '.' || (v[i] >= '0' && v[i] <= '9')) {
		i++
	}
	return v[:i]
}
