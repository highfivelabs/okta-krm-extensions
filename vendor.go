// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"net/http"

	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Vendor is how the manager reaches Okta.
var Vendor = &rest.Vendor{
	Name:           "okta",
	DefaultBaseURL: "", // every Connection names its Okta
	// AllowedHosts: under the "public" endpoint policy (--endpoints),
	// only these. Okta orgs' domains: {org}.okta.com, .oktapreview.com, .okta-emea.com,
	// and the government cells'. An org's custom domain is not one of them:
	// such a Connection names the org's Okta domain.
	AllowedHosts:   []string{"*.okta.com", "*.oktapreview.com", "*.okta-emea.com", "*.okta-gov.com", "*.okta.mil"},
	CredentialKeys: []string{"apiToken"},
	Authorize:      func(r *http.Request, c map[string]string) { r.Header.Set("Authorization", "SSWS "+c["apiToken"]) },
}
