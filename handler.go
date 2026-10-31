package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/proxy"
)

var apiClient = buildAPIClient()

func buildAPIClient() *http.Client {
	transport := &http.Transport{}
	if socks5 := os.Getenv("SOCKS5_PROXY"); socks5 != "" {
		u, err := url.Parse(socks5)
		if err == nil {
			dialer, err := proxy.FromURL(u, proxy.Direct)
			if err == nil {
				if cd, ok := dialer.(proxy.ContextDialer); ok {
					transport.DialContext = cd.DialContext
				}
			}
		}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: transport}
}

func newNetInfo() http.HandlerFunc {
	tmpl, _ := template.New("netinfo").Parse(netInfoHTMLTemplate)

	geo, _ := openGeoDB()

	return func(w http.ResponseWriter, r *http.Request) {
		userAgent := r.Header.Get("User-Agent")

		query := r.URL.Query()
		full := query.Get("type") == "full"

		info := callerInfo(r)
		if query.Has("ip") {
			if !authorized(r) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="ip-info"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			target, err := netip.ParseAddr(query.Get("ip"))
			if err != nil || target.Zone() != "" {
				http.Error(w, "invalid ip", http.StatusBadRequest)
				return
			}
			info = NetInfo{IP: target.Unmap().String()}
			full = true
		}

		if full {
			fullLookup(r.Context(), geo, &info)
		}

		if tmpl != nil {
			if strings.Contains(userAgent, "Mozilla/5.0") {
				buf := new(bytes.Buffer)
				if err := tmpl.Execute(buf, info); err == nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusOK)
					io.Copy(w, buf)
					return
				}
			}
		}

		content, err := json.Marshal(info)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(content)
	}
}

func callerInfo(r *http.Request) NetInfo {
	headers := make(map[string]string, len(r.Header))
	for k, v := range r.Header {
		if strings.HasPrefix(k, "X-Forwarded") || strings.HasPrefix(k, "Cf-") || strings.HasPrefix(k, "Cdn-") || k == "Authorization" {
			continue
		}
		headers[k] = strings.Join(v, ", ")
	}
	return NetInfo{
		Country:   r.Header.Get("Cf-Ipcountry"),
		IP:        parseIP(r),
		UserAgent: r.Header.Get("User-Agent"),
		Headers:   headers,
	}
}

func fullLookup(ctx context.Context, geo *geoDB, info *NetInfo) {
	locCh := make(chan *IPLocation, 1)
	whoisCh := make(chan string, 1)
	geoCh := make(chan *GeoIPLocation, 1)

	go func() {
		if loc, err := ipLocation(ctx, info.IP); err == nil {
			locCh <- loc
		} else {
			locCh <- nil
		}
	}()
	go func() {
		if w, err := whoisLookup(info.IP); err == nil {
			whoisCh <- w
		} else {
			whoisCh <- ""
		}
	}()
	go func() {
		if geo != nil {
			if g, err := geo.lookup(info.IP); err == nil {
				geoCh <- g
				return
			}
		}
		geoCh <- nil
	}()

	info.Location = <-locCh
	info.Whois = <-whoisCh
	info.GeoIP = <-geoCh
}

func ipLocation(ctx context.Context, ip string) (*IPLocation, error) {
	url := fmt.Sprintf(ipLocationURL, ip)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	uid, err := uuid.NewV7()
	if err == nil {
		req.Header.Set("User-Agent", uid.String())
	}
	resp, err := apiClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var data IPLocation
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return &data, nil
}

func whoisLookup(query string) (string, error) {
	result, referral, err := queryWhoisServer("whois.iana.org:43", query)
	if err != nil {
		return "", err
	}
	if referral != "" {
		if referred, _, err := queryWhoisServer(referral+":43", query); err == nil {
			return referred, nil
		}
	}
	return result, nil
}

func queryWhoisServer(server, query string) (string, string, error) {
	conn, err := net.DialTimeout("tcp", server, 10*time.Second)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second)) //nolint:errcheck

	fmt.Fprintf(conn, "%s\r\n", query)

	var buf bytes.Buffer
	io.Copy(&buf, conn) //nolint:errcheck

	text := buf.String()
	return text, parseWhoisReferral(text), nil
}

func parseWhoisReferral(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		for _, prefix := range []string{"refer:", "whois:"} {
			if strings.HasPrefix(lower, prefix) {
				return strings.TrimSpace(line[len(prefix):])
			}
		}
	}
	return ""
}

type NetInfo struct {
	Country   string            `json:"country,omitempty"`
	IP        string            `json:"ip"`
	UserAgent string            `json:"userAgent,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Location  *IPLocation       `json:"location,omitempty"`
	GeoIP     *GeoIPLocation    `json:"geoip,omitempty"`
	Whois     string            `json:"whois,omitempty"`
}

type GeoIPLocation struct {
	City        string  `json:"city"`
	Region      string  `json:"region"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Continent   string  `json:"continent"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

type IPLocation struct {
	City               string  `json:"city"`
	Region             string  `json:"region"`
	RegionCode         string  `json:"region_code"`
	CountryCode        string  `json:"country_code"`
	CountryCodeIso3    string  `json:"country_code_iso3"`
	CountryName        string  `json:"country_name"`
	CountryCapital     string  `json:"country_capital"`
	CountryTld         string  `json:"country_tld"`
	ContinentCode      string  `json:"continent_code"`
	InEu               bool    `json:"in_eu"`
	Postal             string  `json:"postal"`
	Latitude           float64 `json:"latitude"`
	Longitude          float64 `json:"longitude"`
	Timezone           string  `json:"timezone"`
	UtcOffset          string  `json:"utc_offset"`
	CountryCallingCode string  `json:"country_calling_code"`
	Currency           string  `json:"currency"`
	CurrencyName       string  `json:"currency_name"`
	Languages          string  `json:"languages"`
	Asn                string  `json:"asn"`
	Org                string  `json:"org"`
}
