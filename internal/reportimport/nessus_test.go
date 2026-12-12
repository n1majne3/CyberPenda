package reportimport

import (
	"strconv"
	"strings"
	"testing"
)

func TestParseNessusExtractsFieldsAndDeduplicatesItems(t *testing.T) {
	data := []byte(`<NessusClientData_v2><Report name="scan"><ReportHost name="203.0.113.10">
<ReportItem port="443" svc_name="www" protocol="tcp" severity="3" pluginID="1" pluginName="Weak TLS" pluginFamily="General"><synopsis>Weak transport</synopsis><description>Details</description><solution>Fix TLS</solution><plugin_output>TLSv1 enabled</plugin_output><see_also>https://example.test/a&#10;https://example.test/a</see_also><xref>CVE-2024-0001</xref><cvss3_vector>CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:L/I:N/A:N</cvss3_vector></ReportItem>
<ReportItem port="443" svc_name="www" protocol="tcp" severity="3" pluginID="1" pluginName="Weak TLS" pluginFamily="General"><plugin_output>duplicate</plugin_output></ReportItem>
</ReportHost></Report></NessusClientData_v2>`)
	items, err := parseNessus(data)
	if err != nil {
		t.Fatalf("parseNessus: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items=%d", len(items))
	}
	item := items[0]
	if item.cvssVersion != "3.1" || len(item.references) != 2 || item.references[1] != "CVE-2024-0001" {
		t.Fatalf("item=%#v", item)
	}
	if nessusTitle(item) != "Weak TLS on 203.0.113.10:443/tcp" {
		t.Fatalf("title=%q", nessusTitle(item))
	}
}

func TestParseNessusRejectsInvalidInput(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not xml"), []byte(`<NessusClientData_v2><Report name="empty"/></NessusClientData_v2>`)} {
		if _, err := parseNessus(data); err == nil {
			t.Fatalf("invalid input accepted: %q", data)
		}
	}
}

func TestParseNessusMergesDuplicateEvidenceAndIgnoresMetadataForLimit(t *testing.T) {
	var scan strings.Builder
	scan.WriteString(`<NessusClientData_v2><Report name="scan"><ReportHost name="web01">`)
	scan.WriteString(`<ReportItem port="443" protocol="tcp" severity="2" pluginID="1" pluginName="TLS finding" pluginFamily="General"><description>Duplicate without output</description><solution>Fix</solution></ReportItem>`)
	scan.WriteString(`<ReportItem port="443" protocol="tcp" severity="2" pluginID="1" pluginName="TLS finding" pluginFamily="General"><plugin_output>proof from duplicate</plugin_output></ReportItem>`)
	for index := 0; index < maxNessusItems+20; index++ {
		scan.WriteString(`<ReportItem port="0" protocol="tcp" severity="0" pluginID="meta` + strconv.Itoa(index) + `" pluginName="scan metadata" pluginFamily="General"></ReportItem>`)
	}
	scan.WriteString(`</ReportHost></Report></NessusClientData_v2>`)
	items, err := parseNessus([]byte(scan.String()))
	if err != nil {
		t.Fatalf("parseNessus: %v", err)
	}
	if len(items) != 1 || items[0].output != "proof from duplicate" || items[0].description != "Duplicate without output" {
		t.Fatalf("items=%#v", items)
	}
}
