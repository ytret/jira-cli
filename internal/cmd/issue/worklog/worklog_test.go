package worklog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	shellquote "github.com/kballard/go-shellquote"

	"github.com/ankitpokhrel/jira-cli/pkg/jira"
)

func TestWorklogList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rest/api/2/issue/ISSUE-1/worklog" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Query().Get("startAt") {
		case "0":
			_, _ = io.WriteString(w, `{"startAt":0,"total":2,"worklogs":[{"id":"2","author":{"displayName":"Alex Rivera"},"started":"2026-12-02T12:00:00.000+0000","timeSpent":"45m"}]}`)
		case "1":
			_, _ = io.WriteString(w, `{"startAt":1,"total":2,"worklogs":[{"id":"1","author":{"displayName":"Maya Chen"},"started":"2026-12-02T14:30:00.000+0300","timeSpent":"1h 30m","comment":"First line\nSecond line\n\nLast line","timeSpentSeconds":5400}]}`)
		default:
			t.Errorf("unexpected page: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	client := jira.NewClient(jira.Config{Server: server.URL})
	entries, err := client.GetIssueWorklogsRaw(t.Context(), "ISSUE-1")
	if err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	if err := writeWorklogList(&output, entries, false); err != nil {
		t.Fatal(err)
	}
	want := "1  Maya Chen  2026-12-02 14:30 +03:00  1h 30m\n  First line\n  Second line\n\n  Last line\n\n2  Alex Rivera  2026-12-02 12:00 +00:00  45m\n"
	if got := output.String(); got != want {
		t.Errorf("text output = %q, want %q", got, want)
	}

	output.Reset()
	if err := writeWorklogList(&output, entries, true); err != nil {
		t.Fatal(err)
	}
	var raw []struct {
		ID               string `json:"id"`
		Comment          string `json:"comment"`
		TimeSpentSeconds int    `json:"timeSpentSeconds"`
	}
	if err := json.Unmarshal([]byte(output.String()), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw[0].ID != "1" || raw[1].ID != "2" || raw[0].TimeSpentSeconds != 5400 || raw[0].Comment != "First line\nSecond line\n\nLast line" {
		t.Errorf("unexpected raw output: %s", output.String())
	}
}

func TestEmptyWorklogList(t *testing.T) {
	for raw, want := range map[bool]string{false: "No worklogs found.\n", true: "[]\n"} {
		var output strings.Builder
		if err := writeWorklogList(&output, nil, raw); err != nil {
			t.Fatal(err)
		}
		if output.String() != want {
			t.Errorf("raw = %t: output = %q, want %q", raw, output.String(), want)
		}
	}
}

func TestWorklogEdit(t *testing.T) {
	for _, tc := range []struct {
		name          string
		commentFlag   *string
		stdin         string
		editorScript  string
		useNano       bool
		duration      string
		started       string
		wantError     string
		wantNoChanges bool
		wantComment   *string
		wantDuration  string
		wantStarted   string
	}{
		{name: "empty stdin aborts", commentFlag: new("-"), duration: "2h", wantError: "stdin comment is empty"},
		{
			name:         "stdin preserves multiline comment alongside time changes",
			commentFlag:  new("-"),
			stdin:        "First line\nSecond line\n\nLast line\n",
			duration:     "2h",
			started:      "2022-01-01 09:30:00",
			wantComment:  new("First line\nSecond line\n\nLast line\n"),
			wantDuration: "2h",
			wantStarted:  "2022-01-01T09:30:00.000+0100",
		},
		{name: "explicit empty comment clears", commentFlag: new(""), wantComment: new("")},
		{name: "editor unavailable", duration: "2h", wantError: "open worklog comment"},
		{name: "empty editor aborts", editorScript: `: > "$1"`, duration: "2h", wantError: "editor comment is empty"},
		{name: "unchanged editor comment skips update", editorScript: `test "$(cat "$1")" = 'Current *comment*'`, wantNoChanges: true},
		{name: "unchanged comment allows duration update", editorScript: `printf '\n' >> "$1"`, duration: "2h", wantDuration: "2h"},
		{name: "changed editor comment updates", editorScript: `printf 'New line\nSecond line\n' > "$1"`, wantComment: new("New line\nSecond line\n")},
		{name: "editor defaults to nano", useNano: true, editorScript: `printf 'Updated in nano\n' > "$1"`, wantComment: new("Updated in nano\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			editor := filepath.Join(t.TempDir(), "unavailable-editor")
			if tc.editorScript != "" {
				if runtime.GOOS == "windows" {
					t.Skip("requires a shell editor fixture")
				}
				dir := t.TempDir()
				path := filepath.Join(dir, "fake editor.sh")
				if tc.useNano {
					path = filepath.Join(dir, "nano")
				}
				if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.editorScript+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
				editor = shellquote.Join("sh", path)
				if tc.useNano {
					t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
					editor = ""
				}
			}
			t.Setenv("EDITOR", editor)

			var gets, updates atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/rest/api/2/issue/ISSUE-1/worklog/123" {
					t.Errorf("unexpected path: %s", r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch r.Method {
				case http.MethodGet:
					gets.Add(1)
					_, _ = io.WriteString(w, `{"id":"123","comment":"Current *comment*","timeSpent":"1h"}`)
				case http.MethodPut:
					updates.Add(1)
					if r.URL.Query().Get("adjustEstimate") != "auto" {
						t.Errorf("unexpected query: %s", r.URL)
					}
					var update jira.WorklogUpdate
					if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
						t.Error(err)
					}
					if update.TimeSpent != tc.wantDuration || update.Started != tc.wantStarted {
						t.Errorf("unexpected update: %+v", update)
					}
					switch {
					case tc.wantComment == nil && update.Comment != nil:
						t.Errorf("unexpected comment: %q", *update.Comment)
					case tc.wantComment != nil && (update.Comment == nil || *update.Comment != *tc.wantComment):
						t.Errorf("request did not include expected comment %q: %+v", *tc.wantComment, update)
					}
					_, _ = io.WriteString(w, `{}`)
				default:
					t.Errorf("unexpected method: %s", r.Method)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			t.Cleanup(server.Close)

			client := jira.NewClient(jira.Config{Server: server.URL})
			cmd := newCmdEdit()
			cmd.SetContext(t.Context())
			cmd.SetIn(strings.NewReader(tc.stdin))
			var output strings.Builder
			cmd.SetOut(&output)
			opts := editOptions{timeSpent: tc.duration, started: tc.started, timezone: "Europe/Berlin"}
			if tc.commentFlag != nil {
				opts.comment = *tc.commentFlag
				if err := cmd.Flags().Set("comment", opts.comment); err != nil {
					t.Fatal(err)
				}
			}
			if tc.duration != "" {
				if err := cmd.Flags().Set("time-spent", tc.duration); err != nil {
					t.Fatal(err)
				}
			}
			if tc.started != "" {
				if err := cmd.Flags().Set("started", tc.started); err != nil {
					t.Fatal(err)
				}
			}

			err := editWorklog(cmd, client, "ISSUE-1", "123", opts)
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("error = %v, want %q", err, tc.wantError)
			}
			wantGets := 0
			if tc.commentFlag == nil {
				wantGets = 1
			}
			wantUpdates := 0
			if tc.wantError == "" && !tc.wantNoChanges {
				wantUpdates = 1
			}
			if int(gets.Load()) != wantGets || int(updates.Load()) != wantUpdates {
				t.Errorf("requests = %d GET, %d PUT, want %d GET, %d PUT", gets.Load(), updates.Load(), wantGets, wantUpdates)
			}
			if tc.wantNoChanges && output.String() != "No changes.\n" {
				t.Errorf("expected no changes message, got %q", output.String())
			}
		})
	}
}
