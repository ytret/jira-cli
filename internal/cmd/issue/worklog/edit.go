package worklog

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/ankitpokhrel/jira-cli/api"
	"github.com/ankitpokhrel/jira-cli/internal/cmdutil"
	"github.com/ankitpokhrel/jira-cli/pkg/jira"
	"github.com/ankitpokhrel/jira-cli/pkg/surveyext"
)

type editOptions struct {
	timeSpent string
	started   string
	timezone  string
	comment   string
}

func newCmdEdit() *cobra.Command {
	var opts editOptions
	cmd := cobra.Command{
		Use:   "edit ISSUE-KEY WORKLOG-ID",
		Short: "Edit an issue's worklog",
		Long:  "Edit an issue's worklog. Opens the current comment in $EDITOR (or nano) unless --comment is supplied. An empty editor file aborts the edit.",
		Args:  cobra.ExactArgs(2),
		Example: `$ jira issue worklog edit ISSUE-1 10482
$ jira issue worklog edit ISSUE-1 10482 --time-spent "2h" --comment - < comment.txt
$ jira issue worklog edit ISSUE-1 10482 --comment ""`,
		Annotations: map[string]string{
			"help:args": "ISSUE-KEY\tIssue key, eg: ISSUE-1\nWORKLOG-ID\tWorklog ID from jira issue worklog list",
		},
		Run: func(cmd *cobra.Command, args []string) {
			key := cmdutil.GetJiraIssueKey(viper.GetString("project.key"), args[0])
			client := api.DefaultClient(viper.GetBool("debug"))
			cmdutil.ExitIfError(editWorklog(cmd, client, key, args[1], opts))
		},
	}
	cmd.Flags().StringVar(&opts.timeSpent, "time-spent", "", "Updated duration, eg: 2d 1h 30m")
	cmd.Flags().StringVar(&opts.started, "started", "", "Updated start datetime, eg: 2022-01-01 09:30:00")
	cmd.Flags().StringVar(&opts.timezone, "timezone", "UTC", "IANA timezone for --started, eg: Europe/Berlin")
	cmd.Flags().StringVar(&opts.comment, "comment", "", `Replacement comment. Use - to read stdin or "" to clear the comment`)
	return &cmd
}

func editWorklog(cmd *cobra.Command, client *jira.Client, key, id string, opts editOptions) error {
	update := jira.WorklogUpdate{TimeSpent: strings.TrimSpace(opts.timeSpent)}
	if cmd.Flags().Changed("time-spent") && update.TimeSpent == "" {
		return errors.New("--time-spent requires a duration")
	}
	if cmd.Flags().Changed("started") {
		started, err := cmdutil.DateStringToJiraFormatInLocation(opts.started, opts.timezone)
		if err != nil {
			return err
		}
		if started == "" {
			return errors.New("--started requires a start datetime")
		}
		update.Started = started
	} else if cmd.Flags().Changed("timezone") {
		return errors.New("--timezone requires --started")
	}

	if cmd.Flags().Changed("comment") {
		comment, err := worklogCommentInput(cmd.InOrStdin(), opts.comment)
		if err != nil {
			return err
		}
		update.Comment = &comment
	} else {
		current, err := client.GetIssueWorklog(cmd.Context(), key, id)
		if err != nil {
			return err
		}
		update.Comment, err = editWorklogComment(cmd, current.Comment)
		if err != nil {
			return err
		}
		if update.TimeSpent == current.TimeSpent {
			update.TimeSpent = ""
		}
		if update.Started != "" && parseWorklogStart(update.Started).Equal(parseWorklogStart(current.Started)) {
			update.Started = ""
		}
	}

	if update == (jira.WorklogUpdate{}) {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No changes.")
		return err
	}
	if err := client.UpdateIssueWorklog(cmd.Context(), key, id, update); err != nil {
		return err
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "Worklog %s updated on %s.\n", id, key)
	return err
}

func worklogCommentInput(in io.Reader, comment string) (string, error) {
	if comment != "-" {
		if comment != "" && strings.TrimSpace(comment) == "" {
			return "", errors.New("use --comment \"\" to clear the worklog comment")
		}
		return comment, nil
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return "", fmt.Errorf("read worklog comment from stdin: %w", err)
	}
	comment = string(data)
	if strings.TrimSpace(comment) == "" {
		return "", errors.New("worklog edit aborted: stdin comment is empty")
	}
	return comment, nil
}

func editWorklogComment(cmd *cobra.Command, current string) (*string, error) {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "nano"
	}
	comment, err := surveyext.Edit(editor, current, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	if err != nil {
		return nil, fmt.Errorf("open worklog comment in %q: %w", editor, err)
	}
	if strings.TrimSpace(comment) == "" {
		return nil, errors.New("worklog edit aborted: editor comment is empty")
	}
	if normalizeEditorComment(comment) == normalizeEditorComment(current) {
		return nil, nil
	}
	return &comment, nil
}

func normalizeEditorComment(comment string) string {
	return strings.TrimRight(strings.ReplaceAll(comment, "\r\n", "\n"), "\n")
}
