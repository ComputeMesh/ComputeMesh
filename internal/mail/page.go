package mail

import (
	_ "embed"
	"fmt"
	"html"
	"regexp"
	"strings"
)

//go:embed logo.png
var logo []byte

var (
	// One line such as "Review the request: https://..." becomes a button.
	linkLine = regexp.MustCompile(`^([A-Z][A-Za-z ]{1,30}): (https?://\S+)$`)
	// Lines such as "Company: Example" become a table.
	factLine = regexp.MustCompile(`^([A-Z][A-Za-z ]{1,24}): (\S.*)$`)
)

// Footer starts the paragraph that says why someone gets a message.
const Footer = "You receive this email because"

// What a "Status" line looks like: text and background colours.
var tones = map[string][2]string{
	"Succeeded": {"#067647", "#ecfdf3"}, "Online": {"#067647", "#ecfdf3"}, "Accepted": {"#067647", "#ecfdf3"},
	"Approved": {"#067647", "#ecfdf3"}, "Active": {"#067647", "#ecfdf3"},
	"Failed": {"#b42318", "#fef3f2"}, "Offline": {"#b42318", "#fef3f2"}, "Suspended": {"#b42318", "#fef3f2"},
	"Removed": {"#b42318", "#fef3f2"}, "Declined": {"#b42318", "#fef3f2"}, "Not approved": {"#b42318", "#fef3f2"},
	"Waiting for your answer": {"#93370d", "#fffaeb"},
}

const rule = "border-top:1px solid #eaecf0;"

func table(lines []string) (string, bool) {
	var rows strings.Builder
	for i, line := range lines {
		m := factLine.FindStringSubmatch(line)
		if m == nil {
			return "", false
		}
		line, value := "", html.EscapeString(m[2])
		if i > 0 {
			line = rule
		}
		if tone, ok := tones[m[2]]; ok && m[1] == "Status" {
			value = fmt.Sprintf(`<span style="display:inline-block;border-radius:99px;padding:3px 11px;background:%s;color:%s;font-size:13px;font-weight:600">%s</span>`, tone[1], tone[0], value)
		}
		fmt.Fprintf(&rows, `<tr><td style="%spadding:11px 16px;width:130px;color:#667085;font-size:14px;vertical-align:top">%s</td><td style="%spadding:11px 16px 11px 0;font-size:14px;font-weight:500;word-break:break-word">%s</td></tr>`,
			line, html.EscapeString(m[1]), line, value)
	}
	return `<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:22px 0 0;border:1px solid #eaecf0;border-radius:10px;border-collapse:separate">` + rows.String() + `</table>`, true
}

// page lays a message out. All of it is escaped: names in it come from users.
func page(subject, body string) string {
	var text, foot strings.Builder
	first := ""
	for _, block := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if link := linkLine.FindStringSubmatch(block); link != nil {
			fmt.Fprintf(&text, `<table role="presentation" cellpadding="0" cellspacing="0" style="margin:26px 0 0"><tr><td style="background:#1d4ed8;border-radius:8px"><a href="%s" style="display:inline-block;padding:12px 24px;color:#ffffff;font-size:15px;font-weight:600;text-decoration:none">%s</a></td></tr></table>`,
				html.EscapeString(link[2]), html.EscapeString(link[1]))
			continue
		}
		if facts, ok := table(strings.Split(block, "\n")); ok {
			text.WriteString(facts)
			continue
		}
		words := strings.ReplaceAll(html.EscapeString(block), "\n", "<br>")
		if strings.HasPrefix(block, Footer) {
			fmt.Fprintf(&foot, `<p style="margin:0 0 6px">%s</p>`, words)
			continue
		}
		if first == "" {
			first = words
		}
		fmt.Fprintf(&text, `<p style="margin:12px 0 0;color:#475467;font-size:15px;line-height:1.6">%s</p>`, words)
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light"></head>` +
		`<body style="margin:0;padding:0;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#101828">` +
		// What an inbox shows beside the subject.
		`<div style="display:none;max-height:0;overflow:hidden">` + first + `</div>` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5f7"><tr><td align="center" style="padding:36px 16px">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:580px;text-align:left">` +
		`<tr><td style="background:#ffffff;border:1px solid #e4e7ec;border-top:4px solid #1d4ed8;border-radius:12px;padding:28px 36px 36px">` +
		`<table role="presentation" cellpadding="0" cellspacing="0" style="margin:0 0 28px"><tr><td style="padding:0 10px 0 0"><img src="cid:logo" width="32" height="32" alt="" style="display:block"></td><td style="font-size:17px;font-weight:700">ComputeMesh</td></tr></table>` +
		`<h1 style="margin:0;font-size:22px;line-height:1.35;font-weight:700">` + html.EscapeString(subject) + `</h1>` + text.String() +
		`</td></tr><tr><td align="center" style="padding:22px 20px 0;color:#667085;font-size:12px;line-height:1.6">` + foot.String() +
		`<p style="margin:0">ComputeMesh. This is an automatic message; replies are not read.</p></td></tr></table></td></tr></table></body></html>`
}
