package worklog

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/kr/text"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/ankitpokhrel/jira-cli/api"
	"github.com/ankitpokhrel/jira-cli/internal/cmdutil"
	"github.com/ankitpokhrel/jira-cli/pkg/jira"
)

func newCmdList() *cobra.Command {
	var raw bool
	cmd := cobra.Command{
		Use:   "list ISSUE-KEY",
		Short: "List an issue's worklogs in start-time order, oldest first",
		Args:  cobra.ExactArgs(1),
		Example: `$ jira issue worklog list ISSUE-1
$ jira issue worklog list ISSUE-1 --raw`,
		Run: func(cmd *cobra.Command, args []string) {
			key := cmdutil.GetJiraIssueKey(viper.GetString("project.key"), args[0])
			client := api.DefaultClient(viper.GetBool("debug"))
			worklogs, err := client.GetIssueWorklogsRaw(cmd.Context(), key)
			cmdutil.ExitIfError(err)
			cmdutil.ExitIfError(writeWorklogList(cmd.OutOrStdout(), worklogs, raw))
		},
	}
	cmd.Flags().BoolVar(&raw, "raw", false, "Print worklogs as a JSON array")
	return &cmd
}

type listedWorklog struct {
	jira.Worklog
	started time.Time
	raw     json.RawMessage
}

func writeWorklogList(out io.Writer, worklogs []json.RawMessage, raw bool) error {
	entries := make([]listedWorklog, len(worklogs))
	for i, item := range worklogs {
		entry := &entries[i]
		if err := json.Unmarshal(item, &entry.Worklog); err != nil {
			return fmt.Errorf("decode worklog: %w", err)
		}
		entry.started = parseWorklogStart(entry.Started)
		entry.raw = item
	}
	slices.SortStableFunc(entries, func(a, b listedWorklog) int {
		return a.started.Compare(b.started)
	})

	if raw {
		ordered := make([]json.RawMessage, len(entries))
		for i, entry := range entries {
			ordered[i] = entry.raw
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(ordered)
	}
	if len(entries) == 0 {
		_, err := fmt.Fprintln(out, "No worklogs found.")
		return err
	}

	var output strings.Builder
	for i, entry := range entries {
		if i > 0 {
			output.WriteByte('\n')
		}
		started := entry.Started
		if !entry.started.IsZero() {
			started = entry.started.Format("2006-01-02 15:04 -07:00")
		}
		author := entry.Author.DisplayName
		if author == "" {
			author = entry.Author.Name
		}
		_, _ = fmt.Fprintf(&output, "%s  %s  %s  %s\n", entry.ID, author, started, entry.TimeSpent)
		if comment := strings.TrimRight(strings.ReplaceAll(entry.Comment, "\r\n", "\n"), "\r\n"); comment != "" {
			output.WriteString(text.Indent(comment, "  "))
			output.WriteByte('\n')
		}
	}
	_, err := io.WriteString(out, output.String())
	return err
}

func parseWorklogStart(value string) time.Time {
	started, err := time.Parse(jira.RFC3339, value)
	if err != nil {
		started, _ = time.Parse(time.RFC3339, value)
	}
	return started
}
