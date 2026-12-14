package core

import (
	"context"
	"crypto/tls"
	"errors"
	"path/filepath"
	"strings"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
)

// Cached s-ui profiles use a specific SNI and pin the old public key.
// Updated profiles use the IP and the panel's live, renewable certificate.
type legacyTLS struct {
	tag, sni string
	pinned   tls.Certificate
	current  adapter.CertificateProvider
}

func (p *legacyTLS) Type() string                                   { return "legacy_sni" }
func (p *legacyTLS) Tag() string                                    { return p.tag }
func (p *legacyTLS) Start(adapter.StartStage, *adapter.Scope) error { return nil }
func (p *legacyTLS) GetCertificate(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if strings.EqualFold(h.ServerName, p.sni) {
		return &p.pinned, nil
	}
	return p.current.GetCertificate(h)
}

type legacyOptions struct {
	SNI string `json:"sni"`
	Dir string `json:"dir"`
}

func boxContext(current adapter.CertificateProvider) context.Context {
	providers := include.CertificateProviderRegistry()
	certificate.Register(providers, "legacy_sni", func(_ context.Context, _ log.ContextLogger, tag string, o legacyOptions) (adapter.CertificateProviderService, error) {
		if current == nil || o.SNI == "" {
			return nil, errors.New("missing current certificate or legacy SNI")
		}
		pair, err := tls.LoadX509KeyPair(filepath.Join(o.Dir, "legacy.pem"), filepath.Join(o.Dir, "legacy.key"))
		if err != nil {
			return nil, err
		}
		return &legacyTLS{tag, o.SNI, pair, current}, nil
	})
	return box.Context(context.Background(), include.InboundRegistry(), include.OutboundRegistry(), include.EndpointRegistry(), include.DNSTransportRegistry(), include.ServiceRegistry(), providers)
}
