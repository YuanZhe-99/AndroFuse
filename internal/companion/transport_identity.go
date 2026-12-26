package companion

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"slices"
	"sync"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// MarshalIdentity encodes cert (certificate and private key) as PEM, for the phone to keep sealed.
func MarshalIdentity(cert tls.Certificate) ([]byte, error) {
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		return nil, err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	return append(out, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})...), nil
}

// ParseIdentity decodes what MarshalIdentity wrote.
func ParseIdentity(b []byte) (tls.Certificate, error) {
	return tls.X509KeyPair(b, b)
}

// compatibleComputerIDs compares unified IDs without treating a legacy name as a NodeID.
func compatibleComputerIDs(first, second string) bool {
	a, errA := nodeid.Parse(first)
	b, errB := nodeid.Parse(second)
	return errA != nil || errB != nil || a == b
}

// tokenOK checks an auth request's token: with the phone's own pairings (Handler.CheckToken), else
// against the one shared token, in constant time.
func (s *Server) tokenOK(req AuthRequest) bool {
	if s.handler.CheckToken != nil {
		return s.handler.CheckToken(req)
	}
	s.mu.Lock()
	expected := s.token
	s.mu.Unlock()
	return subtle.ConstantTimeCompare([]byte(req.Token), []byte(expected)) == 1
}

// issueToken is the token an allowed pairing returns: the computer's own (Handler.IssueToken),
// else the shared one.
func (s *Server) issueToken(req PairRequest) (string, error) {
	if s.handler.IssueToken != nil {
		return s.handler.IssueToken(req)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, nil
}

// self is how this process introduces itself to Companions (SetClient).
var self struct {
	sync.Mutex
	id, name    string
	endpointsFn func() []string
}

// SetClient sets the id and name this computer gives Companions when it pairs and connects, so a
// phone keeps one pairing per computer and lists it by name.
func SetClient(id, name string) {
	self.Lock()
	self.id, self.name = id, name
	self.Unlock()
}

// SetLocalEndpointsProvider configures a callback returning this desktop's proxy-clean
// AdvertisedEndpoints for authenticated AuthRequest frames.
func SetLocalEndpointsProvider(fn func() []string) {
	self.Lock()
	self.endpointsFn = fn
	self.Unlock()
}

func localEndpoints() []string {
	self.Lock()
	fn := self.endpointsFn
	self.Unlock()
	if fn == nil {
		return nil
	}
	return slices.Clone(fn())
}

func clientID() string {
	self.Lock()
	defer self.Unlock()
	return self.id
}

func clientName() string {
	self.Lock()
	defer self.Unlock()
	if self.name == "" {
		return "AndroFuse-Desktop"
	}
	return self.name
}
