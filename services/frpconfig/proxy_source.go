package frpconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template/parse"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	frpnative "github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
	"gopkg.in/yaml.v3"
	"gorm.io/datatypes"
)

type ProxySource struct {
	Raw          []byte
	Format       pb.FRPConfigFormat
	WorkerTarget *models.Worker
}
type ProxySourceInspection struct {
	Name       string
	ProxyType  string
	ProxyJSON  []byte
	Validation ValidationResult
}

var proxyEnvAction = regexp.MustCompile(`\{\{[^{}]*\}\}`)
var proxyIdentityTemplate = regexp.MustCompile(`(?m)["']?(name|type)["']?\s*[:=][^\n,]*\{\{`)

// InspectProxySource checks the single-proxy boundary without rendering the Master's environment.
func InspectProxySource(source ProxySource) ProxySourceInspection {
	inspection := ProxySourceInspection{}
	if err := validateProxyTemplates(source); err != nil {
		inspection.Validation = invalidResult(err)
		inspection.Validation.BlockingErrors = []string{err.Error()}
		return inspection
	}
	_, proxy, err := decodeProxySource(source)
	masked := false
	if err != nil && bytes.Contains(source.Raw, []byte("{{")) && !proxyIdentityTemplate.Match(source.Raw) {
		raw := proxyEnvAction.ReplaceAll(source.Raw, []byte("0"))
		if !bytes.Contains(raw, []byte("{{")) {
			_, proxy, err = decodeProxySource(ProxySource{Raw: raw, Format: source.Format})
			masked = err == nil
		}
	}
	if err != nil {
		inspection.Validation = invalidResult(err)
		inspection.Validation.BlockingErrors = []string{err.Error()}
		return inspection
	}
	if err := fixedProxyKeys(proxy); err != nil {
		inspection.Validation.BlockingErrors = append(inspection.Validation.BlockingErrors, err.Error())
	}
	inspection.Name, _ = proxy["name"].(string)
	inspection.ProxyType, _ = proxy["type"].(string)
	if strings.TrimSpace(inspection.Name) == "" || utf8.RuneCountInString(inspection.Name) > 255 || strings.Contains(inspection.Name, "{{") {
		inspection.Validation.BlockingErrors = append(inspection.Validation.BlockingErrors, "proxy name must be a fixed nonempty string of at most 255 characters")
	}
	switch inspection.ProxyType {
	case "tcp", "udp", "http", "https", "tcpmux", "stcp", "xtcp", "sudp":
	default:
		inspection.Validation.BlockingErrors = append(inspection.Validation.BlockingErrors, "proxy type must be a fixed supported FRP protocol")
	}
	if inspection.ProxyType == "http" || inspection.ProxyType == "https" {
		domains, _ := proxy["customDomains"].([]any)
		subdomain, _ := proxy["subdomain"].(string)
		if len(domains) == 0 && strings.TrimSpace(subdomain) == "" {
			inspection.Validation.BlockingErrors = append(inspection.Validation.BlockingErrors, "HTTP proxies require customDomains or subdomain")
		}
	}
	for _, field := range []string{"localPort", "remotePort"} {
		if field == "remotePort" && inspection.ProxyType != "tcp" && inspection.ProxyType != "udp" {
			continue
		}
		if field == "localPort" && proxy["plugin"] != nil {
			continue
		}
		if value, ok := proxy[field]; ok && value != nil {
			if text, ok := value.(string); ok && strings.Contains(text, "{{") {
				continue
			}
			raw, err := json.Marshal(value)
			number := new(big.Rat)
			if _, ok := number.SetString(string(raw)); err != nil || !ok || !number.IsInt() || number.Sign() < 0 || number.Cmp(big.NewRat(65535, 1)) > 0 {
				inspection.Validation.BlockingErrors = append(inspection.Validation.BlockingErrors, field+" must be an integer between 0 and 65535")
			}
		}
	}
	if !masked {
		if err = proxyConversionTypes(proxy, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON); err == nil {
			inspection.ProxyJSON, err = json.Marshal(proxy)
		}
		if err != nil {
			inspection.Validation.Warnings = append(inspection.Validation.Warnings, "this source has no lossless JSON form view: "+err.Error())
		}
	}
	var native v1.ClientConfig
	if err := frpnative.LoadConfigure(source.Raw, &native, true); err != nil {
		inspection.Validation.Warnings = append(inspection.Validation.Warnings, err.Error())
	} else {
		config := ClientConfig{Common: native.ClientCommonConfig}
		for _, p := range native.Proxies {
			config.Proxies = append(config.Proxies, p.ProxyConfigurer)
		}
		result := ValidateClient(config)
		inspection.Validation.Warnings = append(inspection.Validation.Warnings, result.Errors...)
		inspection.Validation.Warnings = append(inspection.Validation.Warnings, result.Warnings...)
		inspection.Validation.AgentCompatible = result.AgentCompatible
	}
	if bytes.Contains(source.Raw, []byte("{{")) {
		inspection.Validation.Warnings = append(inspection.Validation.Warnings, "templates are evaluated in the node environment when applying")
	}
	inspection.Validation.Valid = len(inspection.Validation.Errors) == 0 && len(inspection.Validation.BlockingErrors) == 0
	return inspection
}

// 公网地址只记录外部访问事实，不改变代理协议、监听端口或 HTTP 路由。
func ValidateServiceAccessURL(address, proxyType string) error {
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil {
		return fmt.Errorf("invalid public URL: %w", err)
	}
	protocolOK := u.Scheme == proxyType
	if proxyType == "http" || proxyType == "https" {
		protocolOK = u.Scheme == "http" || u.Scheme == "https"
	}
	if !protocolOK || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || ((proxyType == "tcp" || proxyType == "udp") && u.Path != "") {
		return fmt.Errorf("public URL must match the service protocol and contain a host without credentials or query")
	}
	if u.Port() == "" && (u.Scheme == "http" || u.Scheme == "https") {
		return nil
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("public URL requires a valid port")
	}
	return nil
}

func decodeConfigDocument(source ProxySource) (map[string]any, error) {
	var doc map[string]any
	switch source.Format {
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON:
		decoder := json.NewDecoder(bytes.NewReader(source.Raw))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return nil, err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("expected one JSON document")
		}
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML:
		var err error
		doc, err = decodeExactTOML(source.Raw)
		if err != nil {
			return nil, err
		}
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML:
		decoder := yaml.NewDecoder(bytes.NewReader(source.Raw))
		var node yaml.Node
		if err := decoder.Decode(&node); err != nil {
			return nil, err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("expected one YAML document")
		}
		if err := node.Decode(&doc); err != nil {
			return nil, err
		}
		numbers := map[string]json.Number{}
		markYAMLNumbers(&node, numberMarker(doc), numbers)
		if err := node.Decode(&doc); err != nil {
			return nil, err
		}
		doc = restoreProxyNumbers(doc, numbers).(map[string]any)
	default:
		return nil, fmt.Errorf("unsupported config format")
	}
	return doc, nil
}

func decodeProxySource(source ProxySource) (map[string]any, map[string]any, error) {
	doc, err := decodeConfigDocument(source)
	if err != nil {
		return nil, nil, err
	}
	if len(doc) != 1 {
		return nil, nil, fmt.Errorf("only a single proxies entry is allowed; client settings and visitors are outside this editor")
	}
	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 1 {
		return nil, nil, fmt.Errorf("exactly one proxy is required")
	}
	proxy, ok := proxies[0].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("proxy must be an object")
	}
	return doc, proxy, nil
}

func ConvertProxySource(source ProxySource, format pb.FRPConfigFormat) (ProxySource, error) {
	if format == source.Format {
		return ProxySource{Raw: bytes.Clone(source.Raw), Format: format}, nil
	}
	doc, _, err := decodeProxySource(source)
	if err != nil {
		return ProxySource{}, err
	}
	if err := proxyConversionTypes(doc, format); err != nil {
		return ProxySource{}, err
	}
	raw, err := encodeProxyDocument(doc, format)
	if err != nil {
		return ProxySource{}, err
	}
	result := ProxySource{Raw: raw, Format: format}
	if err := validateProxyTemplates(result); err != nil {
		return ProxySource{}, fmt.Errorf("conversion changes template syntax: %w", err)
	}
	return result, nil
}

func PatchProxySource(source ProxySource, patch map[string]json.RawMessage) (ProxySource, error) {
	if len(patch) == 0 {
		return ProxySource{Raw: bytes.Clone(source.Raw), Format: source.Format}, nil
	}
	doc, proxy, err := decodeProxySource(source)
	if err != nil {
		return ProxySource{}, err
	}
	changed := false
	for field, raw := range patch {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if _, ok := proxy[field]; ok {
				delete(proxy, field)
				changed = true
			}
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return ProxySource{}, err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return ProxySource{}, fmt.Errorf("invalid patch value for %s", field)
		}
		current, _ := json.Marshal(proxy[field])
		next, _ := json.Marshal(value)
		if !bytes.Equal(current, next) {
			proxy[field] = value
			changed = true
		}
	}
	if !changed {
		return ProxySource{Raw: bytes.Clone(source.Raw), Format: source.Format}, nil
	}
	if err := proxyConversionTypes(doc, source.Format); err != nil {
		return ProxySource{}, err
	}
	raw, err := encodeProxyDocument(doc, source.Format)
	if err != nil {
		return ProxySource{}, err
	}
	result := ProxySource{Raw: raw, Format: source.Format}
	if err := validateProxyTemplates(result); err != nil {
		return ProxySource{}, fmt.Errorf("patch changes template syntax: %w", err)
	}
	return result, nil
}

func encodeProxyDocument(doc map[string]any, format pb.FRPConfigFormat) ([]byte, error) {
	if format == pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON {
		return json.MarshalIndent(doc, "", "  ")
	}
	converted, err := proxyEncodingValue(doc)
	if err != nil {
		return nil, err
	}
	switch format {
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML:
		return toml.Marshal(converted)
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML:
		return yaml.Marshal(converted)
	default:
		return nil, fmt.Errorf("unsupported proxy config format")
	}
}

// JSON numbers stay exact; refuse a conversion whose target scalar would lose precision.
func proxyEncodingValue(value any) (any, error) {
	switch value := value.(type) {
	case json.Number:
		if integer, err := strconv.ParseInt(string(value), 10, 64); err == nil {
			return integer, nil
		}
		number, err := strconv.ParseFloat(string(value), 64)
		if err != nil {
			return nil, err
		}
		original, ok := new(big.Rat).SetString(string(value))
		encoded, encodedOK := new(big.Rat).SetString(strconv.FormatFloat(number, 'g', -1, 64))
		if !ok || !encodedOK || original.Cmp(encoded) != 0 {
			return nil, fmt.Errorf("number %s cannot be converted without precision loss", value)
		}
		return number, nil
	case map[string]any:
		result := make(map[string]any, len(value))
		for key, item := range value {
			converted, err := proxyEncodingValue(item)
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	case map[any]any:
		result := make(map[any]any, len(value))
		for key, item := range value {
			converted, err := proxyEncodingValue(item)
			if err != nil {
				return nil, err
			}
			convertedKey, err := proxyEncodingValue(key)
			if err != nil {
				return nil, err
			}
			result[convertedKey] = converted
		}
		return result, nil
	case []any:
		result := make([]any, len(value))
		for i, item := range value {
			converted, err := proxyEncodingValue(item)
			if err != nil {
				return nil, err
			}
			result[i] = converted
		}
		return result, nil
	default:
		return value, nil
	}
}

// Templates may fill scalar values, but cannot alter document structure or keys.
func validateProxyTemplates(source ProxySource) error {
	raw := source.Raw
	if !bytes.Contains(raw, []byte("{{")) {
		return nil
	}
	tree := parse.New("proxy")
	tree.Mode = parse.SkipFuncCheck
	parsed, err := tree.Parse(string(raw), "{{", "}}", map[string]*parse.Tree{})
	if err != nil {
		return err
	}
	for _, node := range parsed.Root.Nodes {
		switch node.(type) {
		case *parse.TextNode, *parse.ActionNode:
		default:
			return fmt.Errorf("proxy templates must not change document structure")
		}
	}
	if templateInComment(source) {
		return fmt.Errorf("templates in comments may change proxy scope")
	}
	return nil
}
func fixedProxyKeys(value any) error {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if strings.Contains(key, "{{") {
				return fmt.Errorf("proxy field names must be fixed")
			}
			if err := fixedProxyKeys(item); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range value {
			if err := fixedProxyKeys(item); err != nil {
				return err
			}
		}
	}
	return nil
}
func proxyConversionTypes(value any, format pb.FRPConfigFormat) error {
	switch value := value.(type) {
	case nil:
		if format == pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML {
			return fmt.Errorf("TOML cannot represent null; original source retained")
		}
	case time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		if format != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML {
			return fmt.Errorf("cannot convert temporal scalar without changing its type")
		}
	case map[string]any:
		for _, item := range value {
			if err := proxyConversionTypes(item, format); err != nil {
				return err
			}
		}
	case map[any]any:
		if format != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML {
			return fmt.Errorf("cannot convert non-string mapping keys without changing their type")
		}
		for _, item := range value {
			if err := proxyConversionTypes(item, format); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range value {
			if err := proxyConversionTypes(item, format); err != nil {
				return err
			}
		}
	}
	return nil
}

// Keep decimal tokens exact until the destination encoder can prove they fit.
func numberMarker(document any) string {
	raw := []byte(fmt.Sprint(document))
	marker := "__frpp_number_"
	for bytes.Contains(raw, []byte(marker)) {
		marker += "_"
	}
	return marker
}
func restoreProxyNumbers(value any, numbers map[string]json.Number) any {
	switch value := value.(type) {
	case string:
		if number, ok := numbers[value]; ok {
			return number
		}
	case map[string]any:
		hasNumericKeys := false
		for key := range value {
			if _, ok := numbers[key]; ok {
				hasNumericKeys = true
				break
			}
		}
		if hasNumericKeys {
			restored := map[any]any{}
			for key, item := range value {
				restored[restoreProxyNumbers(key, numbers)] = restoreProxyNumbers(item, numbers)
			}
			return restored
		}
		for key, item := range value {
			value[key] = restoreProxyNumbers(item, numbers)
		}
	case map[any]any:
		restored := make(map[any]any, len(value))
		for key, item := range value {
			restored[restoreProxyNumbers(key, numbers)] = restoreProxyNumbers(item, numbers)
		}
		return restored
	case []any:
		for i, item := range value {
			value[i] = restoreProxyNumbers(item, numbers)
		}
	}
	return value
}
func markYAMLNumbers(node *yaml.Node, marker string, numbers map[string]json.Number) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!float" {
		key := fmt.Sprintf("%s%d", marker, len(numbers))
		number := strings.ReplaceAll(strings.TrimPrefix(node.Value, "+"), "_", "")
		if strings.HasPrefix(number, ".") {
			number = "0" + number
		}
		if strings.HasPrefix(number, "-.") {
			number = "-0" + number[1:]
		}
		if strings.HasSuffix(number, ".") {
			number += "0"
		}
		numbers[key] = json.Number(number)
		node.Tag, node.Value = "!!str", key
	}
	for _, child := range node.Content {
		markYAMLNumbers(child, marker, numbers)
	}
}
func decodeExactTOML(raw []byte) (map[string]any, error) {
	var parser unstable.Parser
	parser.Reset(raw)
	type replacement struct {
		offset, length int
		text           string
	}
	var replacements []replacement
	numbers := map[string]json.Number{}
	var original map[string]any
	if err := toml.Unmarshal(raw, &original); err != nil {
		return nil, err
	}
	marker := numberMarker(original)
	var visit func(*unstable.Node)
	visit = func(node *unstable.Node) {
		if node.Kind == unstable.Float {
			key := fmt.Sprintf("%s%d", marker, len(numbers))
			numbers[key] = json.Number(strings.ReplaceAll(strings.TrimPrefix(string(node.Data), "+"), "_", ""))
			replacements = append(replacements, replacement{int(node.Raw.Offset), int(node.Raw.Length), strconv.Quote(key)})
		}
		children := node.Children()
		for children.Next() {
			visit(children.Node())
		}
	}
	for parser.NextExpression() {
		visit(parser.Expression())
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].offset > replacements[j].offset })
	rewritten := bytes.Clone(raw)
	for _, r := range replacements {
		rewritten = append(append(append([]byte{}, rewritten[:r.offset]...), []byte(r.text)...), rewritten[r.offset+r.length:]...)
	}
	var doc map[string]any
	if err := toml.Unmarshal(rewritten, &doc); err != nil {
		return nil, err
	}
	return restoreProxyNumbers(doc, numbers).(map[string]any), nil
}

// Use the format parsers' comment tokens rather than guessing scalar quoting.
func templateInComment(source ProxySource) bool {
	marker := "987654321012345678"
	for bytes.Contains(source.Raw, []byte(marker)) {
		marker += "9"
	}
	masked := proxyEnvAction.ReplaceAll(source.Raw, []byte(marker))
	switch source.Format {
	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML:
		var parser unstable.Parser
		parser.KeepComments = true
		parser.Reset(masked)
		var hasComment func(*unstable.Node) bool
		hasComment = func(node *unstable.Node) bool {
			for ; node != nil; node = node.Next() {
				if node.Kind == unstable.Comment && bytes.Contains(parser.Raw(node.Raw), []byte(marker)) {
					return true
				}
				if hasComment(node.Child()) {
					return true
				}
			}
			return false
		}
		for parser.NextExpression() {
			if hasComment(parser.Expression()) {
				return true
			}
		}

	case pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML:
		var node yaml.Node
		if yaml.Unmarshal(masked, &node) != nil {
			return false
		}
		var hasComment func(*yaml.Node) bool
		hasComment = func(n *yaml.Node) bool {
			if strings.Contains(n.HeadComment+n.LineComment+n.FootComment, marker) {
				return true
			}
			for _, child := range n.Content {
				if hasComment(child) {
					return true
				}
			}
			return false
		}
		return hasComment(&node)
	}
	return false
}

// BuildClientSourceJSON assembles complete proxy objects without node rendering
// or projecting them through FRP's currently known fields.
func BuildClientSourceJSON(base ClientConfig, sources []ProxySource) ([]byte, error) {
	raw, err := BuildClientJSON(base)
	if err != nil {
		return nil, err
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	var proxies []json.RawMessage
	if err := json.Unmarshal(document["proxies"], &proxies); err != nil && len(document["proxies"]) != 0 {
		return nil, err
	}
	for _, source := range sources {
		if source.WorkerTarget != nil && bytes.Contains(source.Raw, []byte("{{")) {
			return nil, fmt.Errorf("worker proxy templates require node rendering before export")
		}
		_, proxy, err := decodeProxySource(source)
		if err != nil {
			return nil, err
		}
		if err := proxyConversionTypes(proxy, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON); err != nil {
			return nil, err
		}
		if source.WorkerTarget != nil {
			identity := map[string]any{}
			for _, field := range []string{"name", "type", "remotePort", "customDomains", "subdomain"} {
				if value, ok := proxy[field]; ok {
					identity[field] = value
				}
			}
			configJSON, err := json.Marshal(identity)
			if err != nil {
				return nil, err
			}
			var typed models.FRPClientProxyConfig
			if err := json.Unmarshal(configJSON, &typed); err != nil {
				return nil, err
			}
			bound := &models.FRPClientProxy{TypedConfig: datatypes.NewJSONType(typed)}
			if err := bound.SetWorkerIngressConfig(source.WorkerTarget); err != nil {
				return nil, err
			}
			base := bound.TypedConfig.Data().Configurer().GetBaseConfig()
			annotations, _ := proxy["annotations"].(map[string]any)
			if annotations == nil {
				annotations = make(map[string]any)
			}
			for key, value := range base.Annotations {
				annotations[key] = value
			}
			proxy["plugin"], proxy["annotations"], proxy["loadBalancer"] = base.Plugin.ClientPluginOptions, annotations, base.LoadBalancer
			delete(proxy, "localIP")
			delete(proxy, "localPort")
		}
		raw, err := json.Marshal(proxy)
		if err != nil {
			return nil, err
		}
		if source.WorkerTarget != nil {
			raw = bytes.ReplaceAll(raw, []byte("{{"), []byte(`\u007b\u007b`))
		}
		proxies = append(proxies, raw)
	}
	document["proxies"], err = json.Marshal(proxies)
	if err != nil {
		return nil, err
	}
	result, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	if err := validateProxyTemplates(ProxySource{Raw: result, Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}); err != nil {
		return nil, fmt.Errorf("export changes template syntax: %w", err)
	}
	return result, nil
}
