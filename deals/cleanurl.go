package deals

import (
	"net/url"
	"regexp"
	"strings"
)

// Query parameters that carry the real destination inside an affiliate redirect.
var wrapParams = []string{"url", "u", "murl", "ued", "mpre", "dest", "destination", "redirect", "redirect_url", "target", "link", "u1", "r", "return"}

// Tracking / affiliate query parameters dropped from store links.
var trackParams = map[string]bool{
	"tag": true, "ascsubtag": true, "ref": true, "ref_": true, "linkcode": true, "linkid": true, "camp": true,
	"creative": true, "creativeasin": true, "affid": true, "affiliate": true, "aff_id": true, "affiliateid": true,
	"clickid": true, "irclickid": true, "irgwc": true, "sharedid": true, "cjevent": true, "cjdata": true,
	"mkevt": true, "mkcid": true, "mkrid": true, "campid": true, "toolid": true, "customid": true, "mkgroupid": true,
	"_trkparms": true, "_trksid": true, "afsrc": true, "pno": true, "lno": true, "wmlspartner": true, "veh": true,
	"sourceid": true, "adid": true, "gclid": true, "fbclid": true, "mc_cid": true, "mc_eid": true, "ranmid": true,
	"raneaid": true, "ransiteid": true, "ranlinkid": true, "subid": true, "subid1": true, "subid2": true,
	"subid3": true, "ocid": true, "pd_rd_r": true, "pd_rd_w": true, "pd_rd_wg": true, "pf_rd_p": true,
	"pf_rd_r": true, "content-id": true, "iref": true, "smid": true, "th": true, "psc": true, "sprefix": true, "crid": true,
	"utm_source": true, "utm_medium": true, "utm_campaign": true, "utm_term": true, "utm_content": true,
}

var (
	reAmazonASIN = regexp.MustCompile(`/(?:dp|gp/product|gp/aw/d)/([A-Z0-9]{10})`)
	reEbayItem   = regexp.MustCompile(`/itm/(?:[^/]+/)?([0-9]{9,})`)
)

// CleanURL unwraps affiliate redirects (up to 3 layers), drops tracking parameters and
// shortens Amazon and eBay product links to their plain form. Bad input comes back as is.
func CleanURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	for range 3 {
		inner := ""
		q := u.Query()
		for _, p := range wrapParams {
			for k, vs := range q {
				if strings.EqualFold(k, p) && len(vs) > 0 && strings.HasPrefix(strings.ToLower(vs[0]), "http") {
					inner = vs[0]
				}
			}
			if inner != "" {
				break
			}
		}
		nu, err := url.Parse(inner)
		if inner == "" || err != nil || nu.Host == "" || strings.EqualFold(nu.Host, u.Host) {
			break
		}
		u = nu
	}

	host := strings.ToLower(strings.TrimPrefix(u.Host, "www."))
	switch {
	case strings.HasPrefix(host, "amazon."):
		if m := reAmazonASIN.FindStringSubmatch(u.Path); m != nil {
			return "https://www." + host + "/dp/" + m[1]
		}
	case strings.HasPrefix(host, "ebay."):
		if m := reEbayItem.FindStringSubmatch(u.Path); m != nil {
			return "https://www." + host + "/itm/" + m[1]
		}
	}
	q := u.Query()
	for k := range q {
		if trackParams[strings.ToLower(k)] || strings.HasPrefix(strings.ToLower(k), "utm_") {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String()
}
