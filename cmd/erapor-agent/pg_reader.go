package main

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// EraporRefStudent holds reference IDs fetched read-only from e-Rapor SMK PostgreSQL (port 58154).
type EraporRefStudent struct {
	PesertaDidikID string
	NISN           string
	Nama           string
}

// PGClient implements a minimal read-only PostgreSQL v3 wire client supporting trust, cleartext, and md5 auth.
type PGClient struct {
	Addr     string
	User     string
	Password string
	Database string
	Timeout  time.Duration
}

// FetchStudentsByNISN executes a single read-only query against public.peserta_didik on e-Rapor PG.
func (c *PGClient) FetchStudentsByNISN() (map[string]EraporRefStudent, error) {
	if strings.TrimSpace(c.Addr) == "" {
		return nil, errors.New("alamat PostgreSQL e-Rapor kosong")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("tcp", c.Addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("gagal konek PostgreSQL e-Rapor %s: %w", c.Addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if err := c.startup(conn); err != nil {
		return nil, err
	}
	rows, err := c.simpleQuery(conn, "SELECT peserta_didik_id, COALESCE(nisn,''), COALESCE(nama,'') FROM peserta_didik LIMIT 5000")
	if err != nil {
		return nil, err
	}
	out := make(map[string]EraporRefStudent, len(rows))
	for _, r := range rows {
		if len(r) < 3 {
			continue
		}
		nisn := strings.TrimSpace(r[1])
		if nisn == "" {
			continue
		}
		out[nisn] = EraporRefStudent{
			PesertaDidikID: strings.TrimSpace(r[0]),
			NISN:           nisn,
			Nama:           strings.TrimSpace(r[2]),
		}
	}
	return out, nil
}

func (c *PGClient) startup(conn net.Conn) error {
	var body bytes.Buffer
	_ = binary.Write(&body, binary.BigEndian, int32(196608)) // protocol 3.0
	writeCString(&body, "user")
	writeCString(&body, c.User)
	writeCString(&body, "database")
	writeCString(&body, c.Database)
	body.WriteByte(0)

	var pkt bytes.Buffer
	_ = binary.Write(&pkt, binary.BigEndian, int32(body.Len()+4))
	pkt.Write(body.Bytes())
	if _, err := conn.Write(pkt.Bytes()); err != nil {
		return err
	}

	for {
		msgType, payload, err := readPGMsg(conn)
		if err != nil {
			return err
		}
		switch msgType {
		case 'R':
			if len(payload) < 4 {
				return errors.New("auth packet invalid")
			}
			authType := int32(binary.BigEndian.Uint32(payload[:4]))
			switch authType {
			case 0: // AuthOK
			case 3: // CleartextPassword
				if err := writePGPassword(conn, c.Password); err != nil {
					return err
				}
			case 5: // MD5Password
				if len(payload) < 8 {
					return errors.New("md5 salt missing")
				}
				salt := payload[4:8]
				inner := md5Hex([]byte(c.Password + c.User))
				outer := "md5" + md5Hex(append([]byte(inner), salt...))
				if err := writePGPassword(conn, outer); err != nil {
					return err
				}
			default:
				return fmt.Errorf("metode auth PostgreSQL (%d) tidak didukung; gunakan md5/trust atau export mode", authType)
			}
		case 'S', 'K':
			continue
		case 'Z':
			return nil
		case 'E':
			return fmt.Errorf("postgres error: %s", parsePGError(payload))
		}
	}
}

func (c *PGClient) simpleQuery(conn net.Conn, sqlText string) ([][]string, error) {
	var q bytes.Buffer
	q.WriteByte('Q')
	_ = binary.Write(&q, binary.BigEndian, int32(len(sqlText)+1+4))
	writeCString(&q, sqlText)
	if _, err := conn.Write(q.Bytes()); err != nil {
		return nil, err
	}

	var rows [][]string
	for {
		msgType, payload, err := readPGMsg(conn)
		if err != nil {
			return rows, err
		}
		switch msgType {
		case 'D':
			if len(payload) < 2 {
				continue
			}
			cols := int(binary.BigEndian.Uint16(payload[:2]))
			pos := 2
			row := make([]string, 0, cols)
			for i := 0; i < cols && pos+4 <= len(payload); i++ {
				colLen := int(int32(binary.BigEndian.Uint32(payload[pos : pos+4])))
				pos += 4
				if colLen < 0 {
					row = append(row, "")
					continue
				}
				if pos+colLen > len(payload) {
					break
				}
				row = append(row, string(payload[pos:pos+colLen]))
				pos += colLen
			}
			rows = append(rows, row)
		case 'E':
			return rows, fmt.Errorf("postgres query error: %s", parsePGError(payload))
		case 'Z':
			return rows, nil
		}
	}
}

func writeCString(b *bytes.Buffer, s string) {
	b.WriteString(s)
	b.WriteByte(0)
}

func writePGPassword(conn net.Conn, pass string) error {
	var p bytes.Buffer
	p.WriteByte('p')
	_ = binary.Write(&p, binary.BigEndian, int32(len(pass)+1+4))
	writeCString(&p, pass)
	_, err := conn.Write(p.Bytes())
	return err
}

func readPGMsg(conn net.Conn) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint32(hdr[1:5])) - 4
	if length < 0 || length > 16*1024*1024 {
		return 0, nil, fmt.Errorf("invalid pg packet length %d", length)
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(conn, payload); err != nil {
			return 0, nil, err
		}
	}
	return hdr[0], payload, nil
}

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

func parsePGError(payload []byte) string {
	for i := 0; i < len(payload); {
		fieldType := payload[i]
		i++
		if fieldType == 0 {
			break
		}
		end := bytes.IndexByte(payload[i:], 0)
		if end < 0 {
			break
		}
		val := string(payload[i : i+end])
		i += end + 1
		if fieldType == 'M' {
			return val
		}
	}
	return "unknown postgres error"
}
