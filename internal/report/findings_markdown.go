package report

import "strings"

func writeV2Label(output *strings.Builder, label, value string) {
	if isV2Multiline(value) {
		output.WriteString("\n")
		writeV2NamedValue(output, label, value)
		return
	}
	output.WriteString("- **")
	output.WriteString(label)
	output.WriteString(":** ")
	output.WriteString(escapeV2Markdown(value))
	output.WriteString("\n")
}

func writeV2OptionalLabel(output *strings.Builder, label, value string) {
	if value != "" {
		writeV2Label(output, label, value)
	}
}

func writeV2Paragraph(output *strings.Builder, value string) {
	if value != "" {
		output.WriteString("\n")
		if isV2Multiline(value) {
			writeV2LiteralBlock(output, value)
		} else {
			output.WriteString(escapeV2Markdown(value))
			output.WriteString("\n")
		}
	}
}

func writeV2NamedValue(output *strings.Builder, label, value string) {
	output.WriteString("**")
	output.WriteString(label)
	output.WriteString(":**")
	if isV2Multiline(value) {
		output.WriteString("\n\n")
		writeV2LiteralBlock(output, value)
		output.WriteString("\n")
		return
	}
	output.WriteString(" ")
	output.WriteString(escapeV2Markdown(value))
	output.WriteString("\n\n")
}

func writeV2LiteralBlock(output *strings.Builder, value string) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		output.WriteString("    ")
		output.WriteString(line)
		output.WriteString("\n")
	}
}

func isV2Multiline(value string) bool {
	return strings.ContainsAny(value, "\r\n")
}

var v2MarkdownEscaper = strings.NewReplacer(
	"\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
	"<", "\\<", ">", "\\>", "#", "\\#", "|", "\\|", "!", "\\!", "-", "\\-",
	"+", "\\+", ".", "\\.", "=", "\\=", "~", "\\~", "(", "\\(", ")", "\\)",
)

func escapeV2Markdown(value string) string {
	return v2MarkdownEscaper.Replace(value)
}
