package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

// apiVersion é a do Docker 25, a mais antiga com que o projeto se propõe a funcionar.
const apiVersion = "/v1.44"

// docker fala com a API do Docker pelo socket local. São só as chamadas de que
// o juiz precisa, por isso não há dependência do SDK oficial.
type docker struct {
	socket string
	http   *http.Client
}

func newDocker(socket string) *docker {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}
	return &docker{socket: socket, http: &http.Client{Transport: &http.Transport{DialContext: dial}}}
}

// call faz uma chamada JSON. out pode ser nil quando a resposta não interessa.
func (d *docker) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+apiVersion+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := d.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return apiError(method, path, res)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func apiError(method, path string, res *http.Response) error {
	var e struct{ Message string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
	return fmt.Errorf("docker %s %s: %s: %s", method, path, res.Status, e.Message)
}

type attached struct {
	conn *net.UnixConn
	r    *bufio.Reader
}

// attach liga a entrada e as saídas do contêiner a uma conexão só. Depois da
// resposta, a conexão deixa de ser HTTP, e por isso é aberta à mão.
func (d *docker) attach(ctx context.Context, id string) (*attached, error) {
	var dialer net.Dialer
	c, err := dialer.DialContext(ctx, "unix", d.socket)
	if err != nil {
		return nil, err
	}
	conn := c.(*net.UnixConn)
	path := "/containers/" + id + "/attach?stream=1&stdin=1&stdout=1&stderr=1"
	req, err := http.NewRequest("POST", "http://docker"+apiVersion+path, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	r := bufio.NewReader(conn)
	res, err := http.ReadResponse(r, req)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		defer conn.Close()
		return nil, apiError("POST", path, res)
	}
	return &attached{conn: conn, r: r}, nil
}

var errOutputLimit = errors.New("limite de saída atingido")

// readOutput separa stdout e stderr. O Docker manda blocos com um cabeçalho de
// 8 bytes: o primeiro diz de qual saída é, os quatro últimos dizem o tamanho.
func readOutput(r io.Reader, limit int64) (stdout, stderr []byte, err error) {
	var out, errs bytes.Buffer
	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			if err == io.EOF {
				err = nil
			}
			return out.Bytes(), errs.Bytes(), err
		}
		size := int64(binary.BigEndian.Uint32(header[4:]))
		if int64(out.Len()+errs.Len())+size > limit {
			return out.Bytes(), errs.Bytes(), errOutputLimit
		}
		dst := &out
		if header[0] == 2 {
			dst = &errs
		}
		if _, err := io.CopyN(dst, r, size); err != nil {
			return out.Bytes(), errs.Bytes(), err
		}
	}
}

func query(kv ...string) string {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return "?" + v.Encode()
}
