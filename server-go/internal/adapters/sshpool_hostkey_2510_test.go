package adapters

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"os"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// startTwoHostKeySSHServer levanta un servidor SSH real con DOS claves de
// host, que es lo normal en un router: dropbear suele traer RSA, ECDSA y
// ed25519 a la vez. Devuelve la dirección y las dos públicas, en el orden en
// que se añadieron.
func startTwoHostKeySSHServer(t *testing.T, password string) (net.Addr, ssh.PublicKey, ssh.PublicKey) {
	t.Helper()
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edSigner, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatal(err)
	}
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecSigner, err := ssh.NewSignerFromKey(ecPriv)
	if err != nil {
		t.Fatal(err)
	}

	config := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if string(pw) == password {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("password rejected")
		},
	}
	config.AddHostKey(edSigner)
	config.AddHostKey(ecSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _, reqs, _ := ssh.NewServerConn(conn, config)
				go ssh.DiscardRequests(reqs)
			}()
		}
	}()
	return ln.Addr(), edSigner.PublicKey(), ecSigner.PublicKey()
}

// TestDialUsesThePinnedHostKeyType (#2510): con una sola de las claves del
// host fijada, el handshake tiene que pedir ESA y conectar. Sin pedirla, el
// servidor elige y puede presentar la otra, que el comprobador lee como una
// clave que no conoce y la capa de arriba reporta como clave cambiada, con un
// re-onboard pendiente para un host al que no le ha pasado nada.
func TestDialUsesThePinnedHostKeyType(t *testing.T) {
	addr, edPub, ecPub := startTwoHostKeySSHServer(t, "s3cret")
	host := addr.String()

	pool := newTestPool(t)
	pool.SetPassword(host, "root", "s3cret")

	// Solo la ed25519 fijada. La ECDSA del mismo host es igual de legítima y
	// está viva, pero no consta. Se elige así a propósito: con la lista por
	// defecto del cliente (defaultHostKeyAlgos) la ECDSA va ANTES que la RSA y
	// que la ed25519, así que es la que el servidor acabará presentando.
	line := knownhosts.Line([]string{knownhosts.Normalize(addrOf(host))}, edPub) + "\n"
	if err := os.WriteFile(pool.khPath, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	// Primero, la prueba de que el test muerde: sin restringir algoritmos el
	// cliente negocia su preferida (la ed25519) y el host sale como cambiado.
	checker, err := pool.knownHostsChecker()
	if err != nil {
		t.Fatal(err)
	}
	sinRestringir := &ssh.ClientConfig{
		User:            "root",
		Auth:            []ssh.AuthMethod{ssh.Password("s3cret")},
		HostKeyCallback: pool.acceptNew(checker),
		Timeout:         sshDialTimeout,
	}
	if _, err := ssh.Dial("tcp", addrOf(host), sinRestringir); err == nil {
		t.Fatal("sin HostKeyAlgorithms el handshake debería negociar la clave no fijada")
	} else {
		var hk *HostKeyChangedError
		if !errors.As(err, &hk) && !isHostKeyError(err) {
			t.Fatalf("esperaba el falso 'host key changed', obtuve %T: %v", err, err)
		}
		if ssh.FingerprintSHA256(edPub) == ssh.FingerprintSHA256(ecPub) {
			t.Fatal("las dos claves del servidor deberían ser distintas")
		}
		// La clave que el handshake presentó es la que NO consta, que es lo
		// que hace que el fallo se lea como un cambio de clave.
		var hkc *HostKeyChangedError
		if errors.As(err, &hkc) && hkc.NewFP != ssh.FingerprintSHA256(ecPub) {
			t.Fatalf("presentada %s, esperaba la ECDSA %s", hkc.NewFP, ssh.FingerprintSHA256(ecPub))
		}
	}

	// Y ahora el dial del pool, que sí pide la fijada.
	client, err := pool.dial(host)
	if err != nil {
		t.Fatalf("dial con la ed25519 fijada: %v", err)
	}
	if client == nil {
		t.Fatal("dial sin cliente")
	}
	_ = pool.closeSSHClient(client)
}

// TestDialFallsBackWhenThePinnedTypeIsGone (#2510): si el host ya no ofrece
// ninguno de los tipos fijados, que es lo que pasa tras un flash de verdad,
// restringir dejaría un "no matching host key type" donde hace falta el
// diagnóstico de clave cambiada. El dial reintenta sin restringir para que el
// fallo salga tipado y el router se marque como pendiente de re-onboard.
func TestDialFallsBackWhenThePinnedTypeIsGone(t *testing.T) {
	addr, _, _ := startTwoHostKeySSHServer(t, "s3cret")
	host := addr.String()

	pool := newTestPool(t)
	pool.SetPassword(host, "root", "s3cret")

	// Se fija una RSA que este servidor no tiene: ni siquiera ofrece el tipo.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPub, err := ssh.NewPublicKey(&rsaKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(addrOf(host))}, rsaPub) + "\n"
	if err := os.WriteFile(pool.khPath, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = pool.dial(host)
	if err == nil {
		t.Fatal("una clave fijada que el host no tiene no puede conectar")
	}
	if !isHostKeyError(err) {
		t.Fatalf("esperaba el diagnóstico de clave cambiada, obtuve: %v", err)
	}
	if isHostKeyAlgoMismatch(err) {
		t.Fatalf("el fallo no debe quedarse en la negociación de algoritmos: %v", err)
	}
}

// TestPinnedHostKeyAlgos (#2510): qué se le pide al handshake según lo que
// haya fijado. Un host desconocido devuelve nada, que es lo que deja al
// accept-new hacer su trabajo.
func TestPinnedHostKeyAlgos(t *testing.T) {
	dir := t.TempDir()
	kh := dir + "/known_hosts"

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPub, err := ssh.NewPublicKey(&rsaKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edSigner, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatal(err)
	}

	contenido := knownhosts.Line([]string{knownhosts.Normalize("10.0.0.1:22")}, rsaPub) + "\n" +
		knownhosts.Line([]string{knownhosts.Normalize("10.0.0.2:22")}, edSigner.PublicKey()) + "\n" +
		knownhosts.Line([]string{knownhosts.Normalize("10.0.0.3:22")}, rsaPub) + "\n" +
		knownhosts.Line([]string{knownhosts.Normalize("10.0.0.3:22")}, edSigner.PublicKey()) + "\n"
	if err := os.WriteFile(kh, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	checker, err := knownhosts.New(kh)
	if err != nil {
		t.Fatal(err)
	}

	casos := []struct {
		nombre string
		addr   string
		quiero []string
	}{
		{
			// Una RSA fijada vale para las tres firmas: el tipo de la clave es
			// ssh-rsa en las tres y pedir solo ssh-rsa deja fuera a un
			// servidor que ya no firma con SHA-1.
			nombre: "rsa pide también las firmas sha2",
			addr:   "10.0.0.1:22",
			quiero: []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA},
		},
		{nombre: "ed25519", addr: "10.0.0.2:22", quiero: []string{ssh.KeyAlgoED25519}},
		{
			nombre: "dos tipos fijados se piden los dos",
			addr:   "10.0.0.3:22",
			quiero: []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA, ssh.KeyAlgoED25519},
		},
		{nombre: "host desconocido no restringe", addr: "10.0.0.9:22", quiero: nil},
	}

	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			got := pinnedHostKeyAlgos(checker, c.addr)
			if len(got) != len(c.quiero) {
				t.Fatalf("%s = %v, quiero %v", c.addr, got, c.quiero)
			}
			// El orden importa: es la preferencia que se le manda al servidor.
			for i := range c.quiero {
				if got[i] != c.quiero[i] {
					t.Fatalf("%s[%d] = %q, quiero %q (lista %v)", c.addr, i, got[i], c.quiero[i], got)
				}
			}
		})
	}

	if got := pinnedHostKeyAlgos(nil, "10.0.0.1:22"); got != nil {
		t.Fatalf("sin comprobador no se restringe nada, obtuve %v", got)
	}
}

// TestCertAuthorityPinnedDisablesTheRestriction (#2510): knownhosts mete las
// líneas de autoridad en la misma lista que las normales y KeyError.Want no
// las distingue, así que restringir a los algoritmos de la CA podría dejar
// fuera el certificado que presenta el host. Con una autoridad en el fichero
// se renuncia a restringir.
func TestCertAuthorityPinnedDisablesTheRestriction(t *testing.T) {
	dir := t.TempDir()
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edSigner, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatal(err)
	}
	normal := dir + "/known_hosts"
	line := knownhosts.Line([]string{knownhosts.Normalize("10.0.0.1:22")}, edSigner.PublicKey()) + "\n"
	if err := os.WriteFile(normal, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if certAuthorityPinned(normal) {
		t.Fatal("un known_hosts normal no tiene autoridades")
	}

	conCA := dir + "/known_hosts_ca"
	if err := os.WriteFile(conCA, []byte("@cert-authority *.lan "+line), 0o600); err != nil {
		t.Fatal(err)
	}
	if !certAuthorityPinned(conCA) {
		t.Fatal("la línea @cert-authority tiene que detectarse")
	}
	if certAuthorityPinned(dir + "/no-existe") {
		t.Fatal("un fichero que no existe no tiene autoridades")
	}
}
