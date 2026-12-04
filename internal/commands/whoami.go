package commands

import (
	"github.com/spf13/cobra"

	"github.com/rorJeremy/promise-calendar-cli/internal/output"
)

// newWhoamiCmd builds `pcal whoami`.
func newWhoamiCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show who the token belongs to",
		Long:  "Show the person the token belongs to, their role (admin or member), what the\ntoken may do (read or write), and the calendar's time zone.",
		Args:  unknownCommand,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := a.open()
			if err != nil {
				return err
			}
			id, err := a.identity(cmd.Context(), s)
			if err != nil {
				return err
			}
			fields := []output.Field{
				{Label: "Name", Value: id.Name},
				{Label: "Email", Value: id.EmailAddress},
			}
			// An older calendar sends no role: show no Role row then, as
			// auth status does.
			if id.Role != "" {
				fields = append(fields, output.Field{Label: "Role", Value: id.Role})
			}
			fields = append(fields,
				output.Field{Label: "Permission", Value: id.Permission},
				output.Field{Label: "Time zone", Value: id.TimeZone},
				output.Field{Label: "ID", Value: id.ID},
			)
			return a.printer.Print(output.Result{Data: id, Card: &output.Card{Fields: fields}})
		},
	}
}
