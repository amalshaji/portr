package utils

import (
	_ "embed"
	"html/template"
	"strings"
)

//go:embed error-templates/notice.html
var noticeText string

var noticeTemplate = template.Must(template.New("notice").Parse(noticeText))

// NoticePage is a small page with a message, and a link unless it is empty.
func NoticePage(title, message, link, label string) string {
	var page strings.Builder
	if err := noticeTemplate.Execute(&page, map[string]string{"Title": title, "Message": message, "Link": link, "Label": label}); err != nil {
		return title
	}
	return page.String()
}
