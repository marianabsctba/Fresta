package painel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// IPsLocais devolve os endereços IPv4 privados da máquina, o da rota padrão primeiro.
func IPsLocais() []string {
	var ips []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || !ip.IsPrivate() {
			continue
		}
		ips = append(ips, ip.String())
	}
	// A interface da rota padrão vem primeiro (UDP não manda pacote nenhum ao "conectar").
	principal := ""
	if c, err := net.Dial("udp", "192.0.2.1:9"); err == nil {
		principal = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	sort.SliceStable(ips, func(i, j int) bool {
		pi, pj := ips[i] == principal, ips[j] == principal
		if pi != pj {
			return pi
		}
		return strings.HasPrefix(ips[i], "192.168.") && !strings.HasPrefix(ips[j], "192.168.")
	})
	return ips
}

// certificado autoassinado para o celular abrir a página por HTTPS (o navegador só libera
// microfone e câmera em contexto seguro). Fica salvo na pasta de dados para o celular não
// precisar aceitar um certificado novo a cada execução; é refeito se os IPs mudarem.
func certificado(pasta string, ips []string) (tls.Certificate, error) {
	cp, kp := filepath.Join(pasta, "painel-cert.pem"), filepath.Join(pasta, "painel-chave.pem")
	if c, err := tls.LoadX509KeyPair(cp, kp); err == nil {
		if x, err := x509.ParseCertificate(c.Certificate[0]); err == nil && time.Now().Before(x.NotAfter) && cobre(x, ips) {
			return c, nil
		}
	}
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serie, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	modelo := x509.Certificate{
		SerialNumber: serie,
		Subject:      pkix.Name{CommonName: "Fresta painel local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	for _, ip := range ips {
		modelo.IPAddresses = append(modelo.IPAddresses, net.ParseIP(ip))
	}
	der, err := x509.CreateCertificate(rand.Reader, &modelo, &modelo, &chave.PublicKey, chave)
	if err != nil {
		return tls.Certificate{}, err
	}
	kder, err := x509.MarshalECPrivateKey(chave)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	chavePEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder})
	if err := os.WriteFile(cp, certPEM, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(kp, chavePEM, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, chavePEM)
}

func cobre(x *x509.Certificate, ips []string) bool {
	for _, ip := range ips {
		achou := false
		for _, c := range x.IPAddresses {
			if c.String() == ip {
				achou = true
			}
		}
		if !achou {
			return false
		}
	}
	return true
}
