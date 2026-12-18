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

// DockerStandIn is one directory for the whole test process. Its docker
// answers system df and nothing else. On Windows the program is docker.exe,
// because CreateProcess does not run a batch file. CloseDockerStandIn
// removes the directory.
func DockerStandIn(t *testing.T) string {
	t.Helper()
	dockerStandInOnce.Do(func() {
		dockerStandInDir, dockerStandInErr = makeDockerStandIn()
	})
	if dockerStandInErr != nil {
		t.Fatal(dockerStandInErr)
	}
	return dockerStandInDir
}

// CloseDockerStandIn removes the stand-in directory. A test binary calls it
// after the tests, so a Windows run does not leave docker.exe behind.
func CloseDockerStandIn() {
	if dockerStandInDir != "" {
		_ = os.RemoveAll(dockerStandInDir)
	}
}

var (
	dockerStandInOnce sync.Once
	dockerStandInDir  string
	dockerStandInErr  error
)

func makeDockerStandIn() (string, error) {
	dir, err := os.MkdirTemp("", "sweep-docker-")
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		if err := compileDockerExe(dir); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		return dir, nil
	}
	out := filepath.Join(dir, "answer.txt")
	if err := os.WriteFile(out, []byte(DockerStandInOutput), 0o644); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1\" != system ] || [ \"$2\" != df ]; then\n" +
		"\techo refusing >&2\n" +
		"\texit 2\n" +
		"fi\n" +
		"cat \"" + out + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func compileDockerExe(dir string) error {
	src, err := os.MkdirTemp("", "sweep-docker-src-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(src)
	program := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n" +
		"\tif len(os.Args) != 5 || os.Args[1] != \"system\" || os.Args[2] != \"df\" || os.Args[3] != \"--format\" || os.Args[4] != \"{{json .}}\" {\n" +
		"\t\tfmt.Fprintf(os.Stderr, \"refusing %q\\n\", os.Args[1:])\n" +
		"\t\tos.Exit(2)\n" +
		"\t}\n" +
		"\tfmt.Print(" + strconv.Quote(DockerStandInOutput) + ")\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(program), 0o644); err != nil {
		return err
	}
	mod := "module stubdocker\n\ngo " + goModVersion(runtime.Version()) + "\n"
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte(mod), 0o644); err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "docker.exe"), ".")
	cmd.Dir = src
	if msg, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build docker stand-in: %w\n%s", err, msg)
	}
	return nil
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
