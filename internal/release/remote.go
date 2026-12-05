package release

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// remoteTimeout bounds the look at origin, which must never hold up a command.
var remoteTimeout = 5 * time.Second

// NewerOriginTag returns the highest MAJOR.MINOR.PATCH tag on origin when it is
// higher than every such tag in the git repository containing dir. It reports
// false when that cannot be told: no origin, no answer in time, or no local tags.
func NewerOriginTag(dir string) (string, bool) {
	local, err := LatestTag(dir)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteTimeout)
	defer cancel()
	// Without a remote of that name, ls-remote would read "origin" as a path.
	if _, err := quietGit(ctx, dir, "remote", "get-url", "origin"); err != nil {
		return "", false
	}
	out, err := quietGit(ctx, dir, "ls-remote", "--tags", "--refs", "origin")
	if err != nil {
		return "", false
	}
	return higherTag(out, local)
}

// higherTag returns the highest version tag in ls-remote output that is higher
// than floor. Prerelease and floating tags such as v1 are not version tags.
func higherTag(lsRemote string, floor Version) (string, bool) {
	name := ""
	for _, line := range strings.Split(lsRemote, "\n") {
		_, tag, found := strings.Cut(line, "refs/tags/")
		if v, err := ParseVersion(tag); found && err == nil && floor.less(v) {
			floor, name = v, strings.TrimSpace(tag)
		}
	}
	return name, name != ""
}

// quietGit runs git in dir such that it fails instead of asking for credentials.
func quietGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "GCM_INTERACTIVE=never")
	if ssh := batchSSH(ctx, dir); ssh != "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND="+ssh)
	}
	// A killed git can leave a helper holding the output pipe open.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

// batchSSH returns the ssh command git would use, told not to prompt. It returns
// "" when GIT_SSH names the program, as that one may not take ssh options.
func batchSSH(ctx context.Context, dir string) string {
	ssh := os.Getenv("GIT_SSH_COMMAND")
	if ssh == "" {
		out, _ := exec.CommandContext(ctx, "git", "-C", dir, "config", "--get", "core.sshCommand").Output()
		ssh = strings.TrimSpace(string(out))
	}
	if ssh == "" {
		if os.Getenv("GIT_SSH") != "" {
			return ""
		}
		ssh = "ssh"
	}
	return ssh + " -oBatchMode=yes"
}
