package sub

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/srs"
	"gopkg.in/yaml.v3"
)

// Exercise the URLs from actual subscriptions without a production key.
func TestRemoteRuleFiles(t *testing.T) {
	if os.Getenv("VPSP_NET_TEST") == "" {
		t.Skip("set VPSP_NET_TEST=1 to download public routing data")
	}
	var c struct {
		URLs map[string]string `yaml:"geox-url"`
	}
	if err := yaml.Unmarshal([]byte(clashHead), &c); err != nil {
		t.Fatal(err)
	}
	b, err := SingBox(params(t))
	if err != nil {
		t.Fatal(err)
	}
	var sb struct {
		Route struct {
			Sets []struct{ Tag, URL string } `json:"rule_set"`
		}
	}
	if err := json.Unmarshal(b, &sb); err != nil {
		t.Fatal(err)
	}
	if len(c.URLs) != 4 || len(sb.Route.Sets) != 3 {
		t.Fatal("missing rule sources")
	}
	for _, set := range sb.Route.Sets {
		c.URLs[set.Tag] = set.URL
	}
	for name, url := range c.URLs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := http.Client{Timeout: 45 * time.Second}
			r, err := client.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			if r.StatusCode != http.StatusOK {
				t.Fatal(r.Status)
			}
			data, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "mmdb", "asn":
				if !bytes.Contains(data, []byte("\xab\xcd\xefMaxMind.com")) {
					t.Fatal("missing MaxMind metadata")
				}
			case "geoip", "geosite":
				if len(data) < 1024 || data[0] != 0x0a || !bytes.Contains(data, []byte("CN")) {
					t.Fatal("invalid geodata")
				}
				if name == "geosite" && !bytes.Contains(data, []byte("ANTHROPIC")) {
					t.Fatal("missing Anthropic site category")
				}
			default:
				if _, err := srs.Read(bytes.NewReader(data), false); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("%d bytes", len(data))
		})
	}
}
