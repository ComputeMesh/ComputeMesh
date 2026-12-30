package s3

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Checks says what to try with a bucket.
type Checks struct {
	Folder string `json:"folder"` // "" is the whole bucket
	List   bool   `json:"list"`
	Read   bool   `json:"read"`
	Write  bool   `json:"write"`
	Delete bool   `json:"delete"`
}

// Result is what one check found.
type Result struct {
	Check string `json:"check"`
	OK    bool   `json:"ok"`
	Text  string `json:"text"`
}

// Check tries the bucket. Writing adds one file called name in the folder,
// which is the only file that is ever read whole or deleted.
func (b Bucket) Check(ctx context.Context, client *http.Client, want Checks, name string) []Result {
	found := []Result{}
	say := func(check string, err error, text string) bool {
		if err != nil {
			text = err.Error()
		}
		found = append(found, Result{check, err == nil, text})
		return err == nil
	}
	file, content := want.Folder+name, []byte("ComputeMesh wrote this file to test the connection. You can delete it.\n")
	var files []Object
	if want.List || (want.Read && !want.Write) {
		var err error
		files, err = b.List(ctx, client, want.Folder)
		if text := fmt.Sprintf("%d files seen", len(files)); want.List || err != nil {
			switch len(files) {
			case 1:
				text = "1 file seen"
			case 1000:
				text = "1,000 files or more"
			}
			if !say("list", err, text) {
				want.Read = want.Read && want.Write // nothing known to read
			}
		}
	}
	written := want.Write && say("write", b.do(ctx, client, "PUT", file, content, nil), "Added "+file)
	switch {
	case want.Read && want.Write && !written:
		say("read", errors.New("not tried, because writing failed"), "")
	case want.Read && want.Write:
		var got bytes.Buffer
		err := b.do(ctx, client, "GET", file, nil, &got)
		if err == nil && !bytes.Equal(got.Bytes(), content) {
			err = errors.New("the file came back changed")
		}
		say("read", err, "Read the test file back")
	case want.Read:
		at := -1
		for i, o := range files {
			if !strings.HasSuffix(o.Key, "/") {
				at = i
				break
			}
		}
		if at < 0 {
			say("read", errors.New("there is no file to read here: also choose Write, or add a file"), "")
		} else {
			say("read", b.do(ctx, client, "GET", files[at].Key, nil, nil), "Opened "+files[at].Key)
		}
	}
	if want.Delete {
		switch {
		case !want.Write:
			say("delete", errors.New("choose Write too: only the test file is ever deleted"), "")
		case !written:
			say("delete", errors.New("not tried, because writing failed"), "")
		default:
			err := b.do(ctx, client, "DELETE", file, nil, nil)
			if err != nil {
				err = fmt.Errorf("%w. Please delete %s yourself", err, file)
			}
			say("delete", err, "Deleted the test file")
		}
	}
	return found
}

// do sends one signed request for one file. Without into, the answer's content
// is not read.
func (b Bucket) do(ctx context.Context, client *http.Client, method, key string, body []byte, into *bytes.Buffer) error {
	link := b.Link(method, key, time.Minute)
	req, err := http.NewRequestWithContext(ctx, method, link, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if method == "PUT" {
		if k, v := UploadHeader(link); k != "" {
			req.Header.Set(k, v)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return unreachable(err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var out struct {
			Code string `xml:"Code"`
		}
		_ = xml.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out)
		return refused(res, out.Code)
	}
	if into != nil {
		_, err = io.Copy(into, io.LimitReader(res.Body, 1<<16))
	}
	return err
}

// unreachable keeps only the cause: the error also carries the signed link.
func unreachable(err error) error {
	var e *url.Error
	if errors.As(err, &e) {
		err = e.Err
	}
	return fmt.Errorf("cannot reach the storage: %w", err)
}

func refused(res *http.Response, code string) error {
	return fmt.Errorf("the storage refused: %s", strings.TrimSpace(res.Status+" "+code))
}
