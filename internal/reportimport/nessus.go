package reportimport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"pentest/internal/asset"
	"pentest/internal/finding"
)

const maxNessusItems = 500

var ErrInvalidNessus = errors.New("invalid Nessus report")

type nessusReport struct {
	XMLName xml.Name `xml:"NessusClientData_v2"`
	Hosts   []struct {
		Name  string `xml:"name,attr"`
		Items []struct {
			Port         string   `xml:"port,attr"`
			Service      string   `xml:"svc_name,attr"`
			Protocol     string   `xml:"protocol,attr"`
			Severity     string   `xml:"severity,attr"`
			PluginID     string   `xml:"pluginID,attr"`
			PluginName   string   `xml:"pluginName,attr"`
			PluginFamily string   `xml:"pluginFamily,attr"`
			Description  string   `xml:"description"`
			Solution     string   `xml:"solution"`
			Synopsis     string   `xml:"synopsis"`
			Output       string   `xml:"plugin_output"`
			SeeAlso      string   `xml:"see_also"`
			XRefs        []string `xml:"xref"`
			CVSS3Vector  string   `xml:"cvss3_vector"`
			CVSSVector   string   `xml:"cvss_vector"`
		} `xml:"ReportItem"`
	} `xml:"Report>ReportHost"`
}

type nessusItem struct {
	host, port, service, protocol, severity, pluginID, pluginName, pluginFamily string
	description, solution, synopsis, output                                     string
	references                                                                  []string
	cvssVersion, cvssVector                                                     string
}

func parseNessus(data []byte) ([]nessusItem, error) {
	if len(data) == 0 || len(data) > 20<<20 || !utf8.Valid(data) {
		return nil, ErrInvalidNessus
	}
	var parsed nessusReport
	decoder := xml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&parsed); err != nil {
		return nil, ErrInvalidNessus
	}
	items := []nessusItem{}
	seen := map[string]int{}
	for _, host := range parsed.Hosts {
		hostName := strings.TrimSpace(host.Name)
		if hostName == "" {
			return nil, ErrInvalidNessus
		}
		for _, raw := range host.Items {
			item := nessusItem{
				host: hostName, port: strings.TrimSpace(raw.Port), service: strings.TrimSpace(raw.Service), protocol: strings.TrimSpace(raw.Protocol),
				severity: strings.TrimSpace(raw.Severity), pluginID: strings.TrimSpace(raw.PluginID), pluginName: strings.TrimSpace(raw.PluginName),
				pluginFamily: strings.TrimSpace(raw.PluginFamily), description: strings.TrimSpace(raw.Description), solution: strings.TrimSpace(raw.Solution),
				synopsis: strings.TrimSpace(raw.Synopsis), output: strings.TrimSpace(raw.Output),
			}
			item.references = nessusReferences(raw.SeeAlso, raw.XRefs)
			item.cvssVersion, item.cvssVector = nessusCVSS(raw.CVSS3Vector, raw.CVSSVector)
			if item.pluginID == "" || item.pluginName == "" || !nessusItemHasContent(item) {
				continue
			}
			key := strings.Join([]string{normalizedNessusHost(item.host), item.port, item.protocol, item.pluginID}, "\x00")
			if index, duplicate := seen[key]; duplicate {
				items[index] = mergeNessusDuplicate(items[index], item)
				continue
			}
			seen[key] = len(items)
			items = append(items, item)
			if len(items) > maxNessusItems {
				return nil, ErrInvalidNessus
			}
		}
	}
	if len(items) == 0 {
		return nil, ErrInvalidNessus
	}
	return items, nil
}

func nessusItemHasContent(item nessusItem) bool {
	return item.output != "" || item.description != "" || item.synopsis != "" || item.solution != "" || len(item.references) != 0 || item.cvssVector != ""
}

func mergeNessusDuplicate(primary, extra nessusItem) nessusItem {
	for _, pair := range []struct{ current, incoming *string }{
		{&primary.description, &extra.description}, {&primary.solution, &extra.solution}, {&primary.synopsis, &extra.synopsis}, {&primary.output, &extra.output},
	} {
		if *pair.current == "" {
			*pair.current = *pair.incoming
		}
	}
	if primary.cvssVector == "" {
		primary.cvssVersion, primary.cvssVector = extra.cvssVersion, extra.cvssVector
	}
	seenReferences := map[string]bool{}
	references := []string{}
	for _, reference := range append(primary.references, extra.references...) {
		if !seenReferences[reference] {
			seenReferences[reference] = true
			references = append(references, reference)
		}
	}
	primary.references = references
	return primary
}

func nessusReferences(seeAlso string, xrefs []string) []string {
	seen := map[string]bool{}
	values := []string{}
	for _, value := range append(strings.Split(seeAlso, "\n"), xrefs...) {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	return values
}

func nessusCVSS(cvss3, cvss2 string) (string, string) {
	for _, candidate := range []string{cvss3, cvss2} {
		candidate = strings.TrimSpace(candidate)
		if strings.HasPrefix(candidate, "CVSS:4.0/") {
			return "4.0", candidate
		}
		if strings.HasPrefix(candidate, "CVSS:3.1/") {
			return "3.1", candidate
		}
	}
	return "", ""
}

func nessusSeverity(value string) (finding.Severity, error) {
	level, err := strconv.Atoi(value)
	if err != nil {
		return "", ErrInvalidNessus
	}
	switch level {
	case 0:
		return finding.SeverityInfo, nil
	case 1:
		return finding.SeverityLow, nil
	case 2:
		return finding.SeverityMedium, nil
	case 3:
		return finding.SeverityHigh, nil
	case 4:
		return finding.SeverityCritical, nil
	default:
		return "", ErrInvalidNessus
	}
}

func truncateBytes(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for len(value) > limit {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	return value
}

func nessusTitle(item nessusItem) string {
	endpoint := normalizedNessusHost(item.host)
	if item.port != "" {
		endpoint += ":" + item.port
	}
	if item.protocol != "" {
		endpoint += "/" + item.protocol
	}
	return truncateBytes(item.pluginName+" on "+endpoint, 240)
}

func nessusDescription(item nessusItem) string {
	if item.synopsis == "" {
		return item.description
	}
	if item.description == "" {
		return item.synopsis
	}
	return item.synopsis + "\n\n" + item.description
}

func nessusAssetInput(host string) asset.Input {
	kind := asset.TypeSubdomain
	if net.ParseIP(host) != nil {
		kind = asset.TypeIP
	}
	return asset.Input{Type: kind, Value: host, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

func nessusSourceKey(item nessusItem) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{normalizedNessusHost(item.host), item.port, item.protocol, item.pluginID}, "\x00")))
	return "nessus-" + hex.EncodeToString(sum[:])[:24]
}

func nessusEvidenceID(item nessusItem, artifactHash string) string {
	return nessusSourceKey(item) + "-" + artifactHash[:16]
}

func normalizedNessusHost(host string) string {
	if ip, err := netip.ParseAddr(strings.TrimSpace(host)); err == nil {
		return ip.String()
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func findingInputForNessus(item nessusItem, assetID, artifactRef string, artifactHash string, artifactSize int64) (finding.Input, error) {
	severity, err := nessusSeverity(item.severity)
	if err != nil {
		return finding.Input{}, err
	}
	input := finding.Input{
		Title: nessusTitle(item), SourceKey: nessusSourceKey(item), Status: finding.StatusDraft, Severity: severity, Category: item.pluginFamily,
		Summary: item.synopsis, Description: nessusDescription(item), Proof: item.output, Recommendation: item.solution,
		References: item.references, CVSSVersion: item.cvssVersion, CVSSVector: item.cvssVector,
		AssetIDs: []string{assetID},
		Evidence: []finding.EvidenceInput{{
			ID: nessusEvidenceID(item, artifactHash), ArtifactType: "nessus_plugin_output", Summary: item.pluginName,
			MediaType: "text/plain", ArtifactRef: artifactRef, SHA256: artifactHash, Size: artifactSize,
			Snapshot: item.output,
		}},
	}
	input.SourceSnapshot = sourceSnapshotFromInput(input)
	return input, nil
}
