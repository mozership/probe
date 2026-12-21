package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/mask"
)

func TestReport_WriteMarkdown_Differences(t *testing.T) {
	r := &Report{Jobs: []Job{{Name: "Account", Steps: []Step{
		{Index: 0, Name: "Get", Baseline: &ResponseComparison{Differences: []Difference{
			{Path: "res.body.admin", Change: "changed from false to true"},
			{Path: "res.body.role", Change: `added as "<redacted>"`},
		}}},
		{Index: 1, Name: "List", Baseline: &ResponseComparison{}},
		{Index: 2, Name: "Not compared"},
	}}}}
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	want := "## What Changed Since the Baseline\n\n" +
		"| Job | Step | Differences |\n" +
		"|---|---|---|\n" +
		"| Account | 0. Get | `res.body.admin` changed from false to true, `res.body.role` added as &#34;&lt;redacted&gt;&#34; |\n" +
		"\n1 of 2 responses compared are as the baseline's.\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("markdown =\n%s\nwant it to contain\n%s", b.String(), want)
	}
}

func TestReport_WriteMarkdown_NoDifferences(t *testing.T) {
	r := &Report{Jobs: []Job{{Name: "J", Steps: []Step{{Name: "S", Baseline: &ResponseComparison{}}}}}}
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "## What Changed Since the Baseline\n\n1 of 1 responses compared are as the baseline's.\n") || strings.Contains(b.String(), "| Differences |") {
		t.Errorf("markdown = %s", b.String())
	}
}

func TestReport_Mask_Differences(t *testing.T) {
	m := mask.New([]string{"KEY"}, map[string]string{"KEY": "hidden-value"})
	r := &Report{Jobs: []Job{{Steps: []Step{{
		Volatile: []string{"res.body.hidden-value"},
		Baseline: &ResponseComparison{Differences: []Difference{{Path: "res.hidden-value", Change: `changed from "hidden-value" to "x"`}}},
	}}}}}
	r.Mask(m)
	var b bytes.Buffer
	if err := r.WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "hidden-value") {
		t.Errorf("report = %s, want the secret masked", b.String())
	}
}
