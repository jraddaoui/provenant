// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Exercise worker loss in the disposable local stack. Never targets another cluster.
package main

import (
	"archive/tar"
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	temporalsdk_client "go.temporal.io/sdk/client"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	stage := flag.String("stage", "extract-information-package", "activity at which to kill the owning pod")
	confirm := flag.Bool("confirm-worker-loss", false, "allow killing local provenant-server pods")
	flag.Parse()
	if !*confirm {
		return errors.New("requires --confirm-worker-loss")
	}
	switch *stage {
	case "extract-information-package", "create-ocfl-object", "publish-ocfl-object":
	default:
		return errors.New("unsupported stage")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	tc, err := temporalsdk_client.DialContext(ctx, temporalsdk_client.Options{HostPort: "127.0.0.1:17233", Namespace: "provenant"})
	if err != nil {
		return err
	}
	defer tc.Close()
	root, err := os.MkdirTemp("", "provenant-recovery-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	archive, err := os.Create(filepath.Join(root, "recovery.tar"))
	if err != nil {
		return err
	}
	tw := tar.NewWriter(archive)
	random := rand.New(rand.NewPCG(17, 29))
	buf := make([]byte, 128*1024)
	expected := map[string]string{}
	for i := range 1536 {
		for n := range buf {
			buf[n] = byte(random.Uint32())
		}
		name := fmt.Sprintf("file-%05d", i)
		expected[name] = fmt.Sprintf("%x", sha256.Sum256(buf))
		if err = tw.WriteHeader(&tar.Header{Name: "wrapper/" + name, Mode: 0600, Size: int64(len(buf))}); err != nil {
			return err
		}
		if _, err = tw.Write(buf); err != nil {
			return err
		}
	}
	if err = tw.Close(); err != nil {
		return err
	}
	if err = archive.Close(); err != nil {
		return err
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", "recovery.tar")
		if err == nil {
			f, e := os.Open(filepath.Join(root, "recovery.tar"))
			if e == nil {
				_, e = io.Copy(part, f)
				e = errors.Join(e, f.Close())
			}
			err = e
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:8080/api/information-packages/upload", pr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	var accepted struct{ UUID string }
	err = json.NewDecoder(res.Body).Decode(&accepted)
	res.Body.Close()
	if err != nil {
		return err
	}
	if res.StatusCode != 202 || accepted.UUID == "" {
		return errors.New("upload rejected")
	}
	fmt.Printf("package=%s target=%s\n", accepted.UUID, *stage)
	killed := false
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		desc, e := tc.DescribeWorkflowExecution(ctx, "create-ocfl-"+accepted.UUID, "")
		if e == nil {
			for _, a := range desc.PendingActivities {
				if a.ActivityType.GetName() == *stage && a.State.String() == "Started" {
					cmd := exec.CommandContext(ctx, "kubectl", "--context", "k3d-provenant", "-n", "provenant", "delete", "pod", "-l", "app=provenant-server", "--grace-period=0", "--force")
					out, e := cmd.CombinedOutput()
					if e != nil {
						return fmt.Errorf("kill worker: %w: %s", e, out)
					}
					fmt.Printf("worker killed during %s\n", *stage)
					killed = true
					break
				}
			}
		}
		if killed {
			break
		}
		if e == nil && desc.WorkflowExecutionInfo.Status.String() != "Running" {
			return fmt.Errorf("workflow ended before requested fault: %s", desc.WorkflowExecutionInfo.Status)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !killed {
		return errors.New("target activity not observed")
	}
	endpoint := "http://127.0.0.1:8080/api/information-packages/" + accepted.UUID
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
		res, e := http.DefaultClient.Do(req)
		if e == nil {
			var a struct{ Status, Failure, Version string }
			e = json.NewDecoder(res.Body).Decode(&a)
			res.Body.Close()
			if e == nil && a.Status == "completed" {
				if a.Version != "v1" {
					return errors.New("recovery created another version")
				}
				break
			}
			if e == nil && (a.Status == "error" || a.Status == "canceled") {
				return fmt.Errorf("recovery failed: %s", a.Failure)
			}
		}
		time.Sleep(time.Second)
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", endpoint+"/download?version=v1", nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("recovery export status %d", res.StatusCode)
	}
	out, err := os.Create(filepath.Join(root, "files.zip"))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, res.Body)
	err = errors.Join(err, out.Close())
	if err != nil {
		return err
	}
	z, err := zip.OpenReader(filepath.Join(root, "files.zip"))
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) != len(expected) {
		return errors.New("recovery lost files")
	}
	for _, f := range z.File {
		r, e := f.Open()
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(h, r)
		e = errors.Join(e, r.Close())
		if e != nil {
			return e
		}
		if expected[f.Name[len("files/"):]] != fmt.Sprintf("%x", h.Sum(nil)) {
			return fmt.Errorf("recovery changed %s", f.Name)
		}
	}
	fmt.Printf("PASS %s: one v1, %d files, 192 MiB streamed export matches source\n", *stage, len(expected))
	return nil
}
