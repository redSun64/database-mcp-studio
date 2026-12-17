package admin

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type options struct {
	DBDriver string
	DBDSN    string
}

// NewCommand creates the interactive super-admin management CLI.
func NewCommand() *cobra.Command {
	opts := &options{}
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Manage the Database MCP Studio super administrator",
	}
	cmd.PersistentFlags().StringVar(&opts.DBDriver, "studio-db-driver", "sqlite", "Studio metadata database driver (sqlite or postgres).")
	cmd.PersistentFlags().StringVar(&opts.DBDSN, "studio-db-dsn", "toolbox-studio.db", "Studio metadata database DSN or SQLite file path.")

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create the single super administrator account",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := context.Background()
			st, err := openStore(ctx, opts)
			if err != nil {
				return err
			}
			defer st.Close()

			count, err := st.CountSuperAdmins(ctx)
			if err != nil {
				return err
			}
			if count > 0 {
				return fmt.Errorf("super admin already exists; refusing duplicate initialization")
			}
			reader := bufio.NewReader(cmd.InOrStdin())
			username, err := promptLine(cmd, reader, "Username: ")
			if err != nil {
				return err
			}
			password, err := promptPassword(cmd, reader, "Password (min 12 chars): ")
			if err != nil {
				return err
			}
			if _, err := st.CreateAdmin(ctx, username, password); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Super admin created.")
			return nil
		},
	}

	resetCmd := &cobra.Command{
		Use:   "reset-password",
		Short: "Reset the super administrator password and revoke all sessions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := context.Background()
			st, err := openStore(ctx, opts)
			if err != nil {
				return err
			}
			defer st.Close()

			reader := bufio.NewReader(cmd.InOrStdin())
			username, err := promptLine(cmd, reader, "Username (leave empty for the existing super admin): ")
			if err != nil {
				return err
			}
			password, err := promptPassword(cmd, reader, "New password (min 12 chars): ")
			if err != nil {
				return err
			}
			user, err := st.ResetAdminPassword(ctx, username, password)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Password reset for %s. All sessions have been revoked.\n", user.Username)
			return nil
		},
	}

	cmd.AddCommand(createCmd, resetCmd)
	return cmd
}

func openStore(ctx context.Context, opts *options) (*store.Store, error) {
	db, err := store.Open(ctx, store.DBConfig{Driver: opts.DBDriver, DSN: opts.DBDSN})
	if err != nil {
		return nil, err
	}
	return store.New(db), nil
}

func promptLine(cmd *cobra.Command, reader *bufio.Reader, label string) (string, error) {
	out := cmd.OutOrStdout()
	fmt.Fprint(out, label)
	line, err := reader.ReadString('\n')
	if err != nil && len(strings.TrimSpace(line)) == 0 && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptPassword(cmd *cobra.Command, reader *bufio.Reader, label string) (string, error) {
	out := cmd.OutOrStdout()
	in := cmd.InOrStdin()
	fmt.Fprint(out, label)
	var password string
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		raw, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		password = string(raw)
	} else {
		line, err := reader.ReadString('\n')
		if err != nil && len(strings.TrimSpace(line)) == 0 && err != io.EOF {
			return "", err
		}
		password = strings.TrimRight(line, "\r\n")
		fmt.Fprintln(out)
	}
	if err := store.ValidatePassword(password); err != nil {
		return "", err
	}
	return password, nil
}
