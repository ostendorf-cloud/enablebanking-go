// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import "net/http"

// PSUHeaders describes the person who triggered this operation. Supply all headers
// the bank lists in ASPSP.RequiredPSUHeaders together. For background calls use
// the zero value. The client sends only nonempty fields and never follows redirects
// with these headers. Never log these values.
type PSUHeaders struct {
	// IPAddress sets Psu-Ip-Address.
	IPAddress string
	// UserAgent sets Psu-User-Agent.
	UserAgent string
	// Referer sets Psu-Referer.
	Referer string
	// Accept sets Psu-Accept.
	Accept string
	// AcceptCharset sets Psu-Accept-Charset.
	AcceptCharset string
	// AcceptEncoding sets Psu-Accept-Encoding.
	AcceptEncoding string
	// AcceptLanguage sets Psu-Accept-Language.
	AcceptLanguage string
	// GeoLocation sets Psu-Geo-Location as latitude,longitude without spaces.
	GeoLocation string
}

func (p PSUHeaders) apply(h http.Header) {
	set := func(name, value string) {
		if value != "" {
			h.Set(name, value)
		}
	}

	set("Psu-Ip-Address", p.IPAddress)
	set("Psu-User-Agent", p.UserAgent)
	set("Psu-Referer", p.Referer)
	set("Psu-Accept", p.Accept)
	set("Psu-Accept-Charset", p.AcceptCharset)
	set("Psu-Accept-Encoding", p.AcceptEncoding)
	set("Psu-Accept-Language", p.AcceptLanguage)
	set("Psu-Geo-Location", p.GeoLocation)
}
