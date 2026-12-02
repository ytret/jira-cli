package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Worklog contains the fields used to display or edit a Jira worklog.
type Worklog struct {
	ID        string `json:"id"`
	Author    User   `json:"author"`
	Started   string `json:"started"`
	TimeSpent string `json:"timeSpent"`
	Comment   string `json:"comment"`
}

// WorklogUpdate contains the worklog fields to update. A nil Comment omits the field.
type WorklogUpdate struct {
	Started   string  `json:"started,omitempty"`
	TimeSpent string  `json:"timeSpent,omitempty"`
	Comment   *string `json:"comment,omitempty"`
}

type worklogPage struct {
	StartAt  int               `json:"startAt"`
	Total    int               `json:"total"`
	Worklogs []json.RawMessage `json:"worklogs"`
}

// GetIssueWorklogsRaw fetches all visible worklogs, preserving each entry's Jira JSON fields.
func (c *Client) GetIssueWorklogsRaw(ctx context.Context, key string) ([]json.RawMessage, error) {
	path := fmt.Sprintf("/issue/%s/worklog", url.PathEscape(key))
	worklogs := []json.RawMessage{}
	for startAt := 0; ; {
		var page worklogPage
		err := c.getWorklog(ctx, fmt.Sprintf("%s?startAt=%d", path, startAt), &page)
		if err != nil {
			return nil, err
		}
		if page.StartAt != startAt {
			return nil, fmt.Errorf("jira: expected worklogs at offset %d, received offset %d", startAt, page.StartAt)
		}
		worklogs = append(worklogs, page.Worklogs...)
		startAt += len(page.Worklogs)
		if startAt >= page.Total || len(page.Worklogs) == 0 {
			return worklogs, nil
		}
	}
}

// GetIssueWorklog fetches a single worklog by issue key and worklog ID.
func (c *Client) GetIssueWorklog(ctx context.Context, key, id string) (*Worklog, error) {
	path := fmt.Sprintf("/issue/%s/worklog/%s", url.PathEscape(key), url.PathEscape(id))
	var worklog Worklog
	if err := c.getWorklog(ctx, path, &worklog); err != nil {
		return nil, err
	}
	return &worklog, nil
}

func (c *Client) getWorklog(ctx context.Context, path string, out any) error {
	res, err := c.GetV2(ctx, path, Header{"Accept": "application/json"})
	if err != nil {
		return err
	}
	if res == nil {
		return ErrEmptyResponse
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return formatUnexpectedResponse(res)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// UpdateIssueWorklog updates a worklog with Jira's automatic remaining estimate adjustment.
func (c *Client) UpdateIssueWorklog(ctx context.Context, key, id string, update WorklogUpdate) error {
	body, err := json.Marshal(update)
	if err != nil {
		return err
	}

	path := fmt.Sprintf("/issue/%s/worklog/%s?adjustEstimate=auto", url.PathEscape(key), url.PathEscape(id))
	res, err := c.PutV2(ctx, path, body, Header{
		"Accept":       "application/json",
		"Content-Type": "application/json",
	})
	if err != nil {
		return err
	}
	if res == nil {
		return ErrEmptyResponse
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return formatUnexpectedResponse(res)
	}
	return nil
}
