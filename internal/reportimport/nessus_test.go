package reportimport

import "testing"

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
