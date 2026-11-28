package geoip

import _ "embed"

// 内嵌国家库来自 https://github.com/sapics/ip-location-db/releases/latest/download/iptoasn-country.mmdb（PDDL-1.0）。
//
//go:embed geoip-country.mmdb.gz
var embeddedCountryDB []byte
