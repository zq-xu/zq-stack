package gitea

import (
	"context"
	"fmt"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// giteaConfig is the config file path inside the container (the official
// image sets GITEA_CUSTOM=/data/gitea).
const giteaConfig = "/data/gitea/conf/app.ini"

// giteaUser is the account gitea runs as inside the container; admin
// commands must run as it, not as root.
const giteaUser = "git"

// ensureAdmin creates the initial admin user once the container is up,
// so `get` can hand out a login instead of an empty user list. Re-runs
// (update) detect the existing user and leave it alone. The commands run
// as the git user: gitea refuses `gitea admin` as root, and docker exec
// defaults to root in the rootful image.
func (s *Service) ensureAdmin(ctx context.Context, m *manifest.Manifest) error {
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		return err
	}
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	listCmd := []string{"gitea", "admin", "user", "list", "--config", giteaConfig}
	out, err := cli.Exec(ctx, adminExec(m, listCmd, ""))
	if err != nil {
		return fmt.Errorf("list gitea users: %w", err)
	}
	if listedUser(out, creds.Username) {
		return nil
	}
	if _, err := cli.Exec(ctx, adminExec(m, createCmd(creds), creds.Password)); err != nil {
		return fmt.Errorf("create gitea admin user: %w", err)
	}
	return nil
}

// adminExec builds an exec request that runs as the gitea user. secret,
// when non-empty, is scrubbed from any error the driver reports.
func adminExec(m *manifest.Manifest, cmd []string, secret string) docker.ExecRequest {
	return docker.ExecRequest{
		Container:   m.Gitea.ContainerName,
		User:        giteaUser,
		Cmd:         cmd,
		RedactWords: []string{secret},
	}
}

// createCmd is the admin-creation command line; it carries the password
// as an argument, hence the redaction on the request.
func createCmd(creds adminCredentials) []string {
	return []string{
		"gitea", "admin", "user", "create", "--admin", "--config", giteaConfig,
		"--username", creds.Username,
		"--password", creds.Password,
		"--email", creds.Email,
		"--must-change-password=false",
	}
}

// listedUser reports whether `gitea admin user list` output already
// carries the username as one of its columns.
func listedUser(listOutput, username string) bool {
	for _, line := range strings.Split(listOutput, "\n") {
		for _, field := range strings.Fields(line) {
			if field == username {
				return true
			}
		}
	}
	return false
}
