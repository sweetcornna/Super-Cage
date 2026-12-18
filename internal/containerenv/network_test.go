package containerenv

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
	"github.com/miekg/dns"
	"github.com/sylvinus/agent-vm/internal/cage"
)

func TestFramesRejectInvalidLengthsAndTruncation(t *testing.T) {
	for _, size := range []uint32{0, 13, maxFrameSize + 1, 0xffffffff} {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], size)
		if _, err := readFrame(bytes.NewReader(header[:]), make([]byte, maxFrameSize)); err == nil {
			t.Fatalf("accepted frame size %d", size)
		}
	}
	var stream bytes.Buffer
	frame := bytes.Repeat([]byte{1}, 64)
	if err := writeFrame(&stream, frame); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(bytes.NewReader(stream.Bytes()[:stream.Len()-1]), make([]byte, maxFrameSize)); err != io.ErrUnexpectedEOF {
		t.Fatalf("truncated frame: %v", err)
	}
}

func TestContainerNetworkARPAndClosedDNS(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { testContainerNetworkARPAndClosedDNS(t, nil) })
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("randomized", func(t *testing.T) { testContainerNetworkARPAndClosedDNS(t, identity) })
}

func testContainerNetworkARPAndClosedDNS(t *testing.T, identity *guestidentity.Identity) {
	network, err := newNetwork(cage.DefaultConfig(), identity)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	host, guest := net.Pipe()
	defer guest.Close()
	done := make(chan error, 1)
	go func() { done <- network.Run(ctx, host) }()
	defer func() {
		cancel()
		guest.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("network did not stop")
		}
	}()
	_ = guest.SetDeadline(time.Now().Add(3 * time.Second))
	guestMACText, gatewayMACText := GuestMAC, GatewayMAC
	if identity != nil {
		guestMACText, gatewayMACText = identity.MACAddress, identity.GatewayMACAddress
	}
	guestMAC, _ := net.ParseMAC(guestMACText)
	gatewayMAC, _ := net.ParseMAC(gatewayMACText)
	arp := &layers.ARP{AddrType: layers.LinkTypeEthernet, Protocol: layers.EthernetTypeIPv4, HwAddressSize: 6, ProtAddressSize: 4, Operation: layers.ARPRequest, SourceHwAddress: guestMAC, SourceProtAddress: net.ParseIP(GuestIP).To4(), DstHwAddress: make([]byte, 6), DstProtAddress: net.ParseIP(GatewayIP).To4()}
	ethernet := &layers.Ethernet{SrcMAC: guestMAC, DstMAC: net.HardwareAddr{255, 255, 255, 255, 255, 255}, EthernetType: layers.EthernetTypeARP}
	buffer := gopacket.NewSerializeBuffer()
	if err := gopacket.SerializeLayers(buffer, gopacket.SerializeOptions{FixLengths: true}, ethernet, arp); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(guest, buffer.Bytes()); err != nil {
		t.Fatal(err)
	}
	response, err := readFrame(guest, make([]byte, maxFrameSize))
	if err != nil {
		t.Fatal(err)
	}
	packet := gopacket.NewPacket(response, layers.LayerTypeEthernet, gopacket.Default)
	answer, ok := packet.Layer(layers.LayerTypeARP).(*layers.ARP)
	if !ok || answer.Operation != layers.ARPReply || !bytes.Equal(answer.SourceHwAddress, gatewayMAC) {
		t.Fatal("virtual gateway did not answer ARP")
	}

	query := new(dns.Msg)
	query.SetQuestion("example.com.", dns.TypeA)
	payload, _ := query.Pack()
	ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.ParseIP(GuestIP), DstIP: net.ParseIP(GatewayIP)}
	udp := &layers.UDP{SrcPort: 41000, DstPort: 53}
	_ = udp.SetNetworkLayerForChecksum(ip)
	ethernet = &layers.Ethernet{SrcMAC: guestMAC, DstMAC: gatewayMAC, EthernetType: layers.EthernetTypeIPv4}
	buffer = gopacket.NewSerializeBuffer()
	if err := gopacket.SerializeLayers(buffer, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ethernet, ip, udp, gopacket.Payload(payload)); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(guest, buffer.Bytes()); err != nil {
		t.Fatal(err)
	}
	response, err = readFrame(guest, make([]byte, maxFrameSize))
	if err != nil {
		t.Fatal(err)
	}
	packet = gopacket.NewPacket(response, layers.LayerTypeEthernet, gopacket.Default)
	dnsLayer := packet.Layer(layers.LayerTypeDNS)
	if dnsLayer == nil {
		t.Fatalf("expected DNS refusal, got %v", packet)
	}
	if network.Gate.Status().Counters.DNSDenied == 0 {
		t.Fatal("DNS bypassed the closed host gate")
	}
}

func TestHostRejectsGuestMalformedFrames(t *testing.T) {
	for _, size := range []uint32{0, 13, 0xffffffff} {
		network, err := NewNetwork(cage.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		host, guest := net.Pipe()
		done := make(chan error, 1)
		go func() { done <- network.Run(context.Background(), host) }()
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], size)
		_, _ = guest.Write(header[:])
		guest.Close()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("accepted size %d", size)
			}
		case <-time.After(time.Second):
			t.Fatal("malformed guest frame blocked host")
		}
	}
}

func TestProcessEndpointClosesIdleProcess(t *testing.T) {
	if os.Getenv("CAGE_CONTAINER_PIPE_TEST") == "1" {
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestProcessEndpointClosesIdleProcess$")
	command.Env = append(os.Environ(), "CAGE_CONTAINER_PIPE_TEST=1")
	endpoint, wait, err := ProcessEndpoint(command)
	if err != nil {
		t.Fatal(err)
	}
	_ = endpoint.SetDeadline(time.Now().Add(3 * time.Second))
	done := make(chan error, 1)
	go func() { _, err := endpoint.Write([]byte("frame")); done <- err }()
	got := make([]byte, 5)
	if _, err := io.ReadFull(endpoint, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != "frame" {
		t.Fatalf("pipe payload %q", got)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	endpoint.Close()
	waited := make(chan struct{})
	go func() { _ = wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("idle helper was not reaped")
	}
}

func TestFrameReadReusesStorageAcrossShortReads(t *testing.T) {
	guest, endpoint := net.Pipe()
	defer guest.Close()
	defer endpoint.Close()
	mac, _ := net.ParseMAC(GuestMAC)
	var frames bytes.Buffer
	for _, size := range []int{maxFrameSize, 14} {
		frame := bytes.Repeat([]byte{0x5a}, size)
		copy(frame[6:], mac)
		if err := writeFrame(&frames, frame); err != nil {
			t.Fatal(err)
		}
	}
	go func() { _, _ = guest.Write(frames.Bytes()); guest.Close() }()
	reader := &boundedFrameConnection{Conn: endpoint}
	var got bytes.Buffer
	var small [3]byte
	for {
		n, err := reader.Read(small[:])
		got.Write(small[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(got.Bytes(), frames.Bytes()) {
		t.Fatal("frame header or payload changed")
	}
}

func writeFrame(writer io.Writer, frame []byte) error {
	return writePacket(writer, append(make([]byte, 4), frame...))
}

func readFrame(reader io.Reader, buffer []byte) ([]byte, error) {
	var header [4]byte
	return readFrameWithHeader(reader, header[:], buffer)
}

type frameWriter struct {
	bytes.Buffer
	writes int
}

func (w *frameWriter) Write(b []byte) (int, error) {
	w.writes++
	return w.Buffer.Write(b)
}
func TestFrameHeaderAndPayloadAreSentTogether(t *testing.T) {
	frame := bytes.Repeat([]byte{7}, maxFrameSize)
	var w frameWriter
	if err := writeFrame(&w, frame); err != nil || w.writes != 1 {
		t.Fatal(w.writes, err)
	}
	got, err := readFrame(&w, make([]byte, maxFrameSize))
	if err != nil || !bytes.Equal(got, frame) {
		t.Fatal("frame contents changed", err)
	}
}
