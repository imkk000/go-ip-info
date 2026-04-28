package main

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
	"github.com/rs/zerolog/log"
)

const dbipCityURL = "https://download.db-ip.com/free/dbip-city-lite-%s.mmdb.gz"

type geoDB struct {
	reader *maxminddb.Reader
}

type mmdbRecord struct {
	City struct {
		Names struct {
			English string `maxminddb:"en"`
		} `maxminddb:"names"`
	} `maxminddb:"city"`
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
		Names   struct {
			English string `maxminddb:"en"`
		} `maxminddb:"names"`
	} `maxminddb:"country"`
	Continent struct {
		Code string `maxminddb:"code"`
	} `maxminddb:"continent"`
	Subdivisions []struct {
		Names struct {
			English string `maxminddb:"en"`
		} `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
		TimeZone  string  `maxminddb:"time_zone"`
	} `maxminddb:"location"`
	Postal struct {
		Code string `maxminddb:"code"`
	} `maxminddb:"postal"`
}

func openGeoDB() (*geoDB, error) {
	path := os.Getenv("GEOIP_DB")
	if path == "" {
		var err error
		path, err = ensureDBIP()
		if err != nil {
			return nil, err
		}
	}
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, err
	}
	return &geoDB{reader: r}, nil
}

func ensureDBIP() (string, error) {
	month := time.Now().UTC().Format("2006-01")
	filename := fmt.Sprintf("dbip-city-lite-%s.mmdb", month)
	path := filepath.Join(os.TempDir(), filename)

	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	url := fmt.Sprintf(dbipCityURL, month)
	log.Info().Str("url", url).Msg("downloading DB-IP City Lite database")

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url) //nolint:gosec,noctx
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %s", resp.Status)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", err
	}
	defer gz.Close()

	tmp, err := os.CreateTemp(os.TempDir(), "dbip-*.mmdb.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := io.Copy(tmp, io.LimitReader(gz, 512<<20)); err != nil {
		tmp.Close()
		return "", err
	}
	tmp.Close()

	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	log.Info().Str("path", path).Msg("DB-IP database ready")
	return path, nil
}

func (g *geoDB) lookup(ipStr string) (*GeoIPLocation, error) {
	addr, err := netip.ParseAddr(ipStr)
	if err != nil {
		return nil, err
	}
	var record mmdbRecord
	if err := g.reader.Lookup(addr).Decode(&record); err != nil {
		return nil, err
	}
	region := ""
	if len(record.Subdivisions) > 0 {
		region = record.Subdivisions[0].Names.English
	}
	return &GeoIPLocation{
		City:        record.City.Names.English,
		Region:      region,
		Country:     record.Country.Names.English,
		CountryCode: record.Country.ISOCode,
		Continent:   record.Continent.Code,
		Postal:      record.Postal.Code,
		Latitude:    record.Location.Latitude,
		Longitude:   record.Location.Longitude,
		Timezone:    record.Location.TimeZone,
	}, nil
}
