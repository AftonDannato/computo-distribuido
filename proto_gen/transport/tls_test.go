package transport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestMutualTLS(t *testing.T) {
	serverCA, serverCAKey := authority(t, 1)
	clientCA, clientCAKey := authority(t, 2)
	foreignCA, foreignCAKey := authority(t, 3)
	serverDir := material(t, "events", x509.ExtKeyUsageServerAuth, serverCA, serverCAKey, clientCA)
	clientDir := material(t, "gateway", x509.ExtKeyUsageClientAuth, clientCA, clientCAKey, serverCA)
	foreignDir := material(t, "foreign", x509.ExtKeyUsageClientAuth, foreignCA, foreignCAKey, serverCA)

	serverCredentials, err := Server(serverDir)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.Creds(serverCredentials))
	healthpb.RegisterHealthServer(server, health.NewServer())
	go server.Serve(listener)
	t.Cleanup(server.Stop)

	noCertificate, err := load(clientDir)
	if err != nil {
		t.Fatal(err)
	}
	noCertificate.ServerName = "events"
	noCertificate.Certificates = []tls.Certificate{}

	for _, tc := range []struct {
		name, dir, serverName string
		allowed               bool
	}{
		{"trusted", clientDir, "events", true},
		{"wrong name", clientDir, "incidents", false},
		{"foreign client", foreignDir, "events", false},
		{"no certificate", "", "events", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			creds := credentials.NewTLS(noCertificate)
			if tc.dir != "" {
				var err error
				creds, err = Client(tc.dir, tc.serverName)
				if err != nil {
					t.Fatal(err)
				}
			}
			conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(creds))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v, RPC error=%v", tc.allowed, err)
			}
		})
	}
}

func authority(t *testing.T, serial int64) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(serial), IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign,
	}
	encoded, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, err = x509.ParseCertificate(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return ca, key
}

func material(t *testing.T, name string, usage x509.ExtKeyUsage, signer *x509.Certificate, signingKey *ecdsa.PrivateKey, peer *x509.Certificate) string {
	t.Helper()
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(10), DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage},
	}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, signer, &key.PublicKey, signingKey)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for file, block := range map[string]*pem.Block{
		"tls.crt": {Type: "CERTIFICATE", Bytes: cert},
		"tls.key": {Type: "EC PRIVATE KEY", Bytes: privateKey},
		"ca.crt":  {Type: "CERTIFICATE", Bytes: peer.Raw},
	} {
		if err := os.WriteFile(filepath.Join(dir, file), pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
