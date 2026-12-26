package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgConn describes how to reach the database for pg_dump and pg_restore. The
// password is passed in the environment, never on the command line, so it does
// not show up in process lists.
type pgConn struct {
	env    []string
	dbname string
}

func parsePGConn(databaseURL string) (pgConn, error) {
	cfg, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return pgConn{}, fmt.Errorf("DATABASE_URL: %w", err)
	}
	env := []string{
		"PGHOST=" + cfg.Host,
		"PGPORT=" + strconv.Itoa(int(cfg.Port)),
		"PGUSER=" + cfg.User,
		"PGDATABASE=" + cfg.Database,
	}
	if cfg.Password != "" {
		env = append(env, "PGPASSWORD="+cfg.Password)
	}
	if u, err := url.Parse(databaseURL); err == nil {
		q := u.Query()
		for param, name := range map[string]string{
			"sslmode": "PGSSLMODE", "sslrootcert": "PGSSLROOTCERT", "sslcert": "PGSSLCERT", "sslkey": "PGSSLKEY",
		} {
			if v := q.Get(param); v != "" {
				env = append(env, name+"="+v)
			}
		}
	}
	return pgConn{env: env, dbname: cfg.Database}, nil
}

// run starts a PostgreSQL client tool and returns an error carrying its
// message if it fails.
func (c pgConn) run(ctx context.Context, bin string, args []string, stdin io.Reader, stdout io.Writer) error {
	path, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("%s not found: install the PostgreSQL client tools (the Docker image includes them) or set PG_DUMP_BIN / PG_RESTORE_BIN", bin)
	}
	var stderr tail
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), c.env...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s failed: %s", bin, msg)
	}
	return nil
}

// tail keeps the last few KB written to it (the end of a tool's error output).
type tail struct{ buf bytes.Buffer }

const tailMax = 4096

func (t *tail) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if t.buf.Len() > tailMax {
		b := t.buf.Bytes()
		t.buf = *bytes.NewBuffer(append([]byte(nil), b[len(b)-tailMax:]...))
	}
	return len(p), nil
}

func (t *tail) String() string { return t.buf.String() }
