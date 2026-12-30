package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"computemesh/internal/store"
)

// A job group runs one job for each file of a folder in the customer's storage.
// Machines take the next file when they are free, so faster ones do more.

// groupResult is where the result of one file goes.
func groupResult(out, in, file string) string { return out + strings.TrimPrefix(file, in) + ".result" }

// openGroup lists the folder and points the request at its largest file, so that
// every check made for one job holds for all of them.
func (s *Server) openGroup(ctx context.Context, account *int64, req *SubmitRequest) (files []string, err error) {
	in, out := strings.Trim(strings.TrimSpace(req.InputFolder), "/")+"/", strings.Trim(strings.TrimSpace(req.OutputFolder), "/")
	switch {
	case req.InputObject != "" || req.OutputObject != "" || req.InputURL != "" || req.OutputURL != "" || len(req.Input) > 0 || req.From != 0:
		return nil, errors.New("give either a folder or one file, not both")
	case req.Split > 1 || req.Verify || req.Always || req.Cluster || req.Confidential || req.Endpoint > 0 || req.Volume != "" || req.SSHKey != "" || req.WebPort > 0:
		return nil, errors.New("a folder runs as plain batch jobs: no splitting, checking, volume, SSH, web app, endpoint or always on")
	case in == "/" || strings.Contains(in, "..") || strings.Contains(out, ".."):
		return nil, errors.New("give the name of a folder in your storage")
	}
	if out == "" {
		out = keyResults + Token()[:12]
	}
	out += "/"
	if strings.HasPrefix(out, in) {
		return nil, errors.New("save the results outside the input folder, or they become input the next time")
	}
	b, err := s.bucket(ctx, account)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errors.New("connect your storage first, on the Storage page")
	} else if err != nil {
		return nil, err
	}
	list, err := b.List(ctx, s.storageClient(b), in)
	if err != nil {
		return nil, err
	}
	var most int64 = -1
	for _, o := range list {
		if strings.HasSuffix(o.Key, "/") || !strings.HasPrefix(o.Key, in) {
			continue // the folder itself
		}
		if len(o.Key) > 900 || len(groupResult(out, in, o.Key)) > 900 {
			return nil, errors.New("a file name in this folder is too long")
		}
		files = append(files, o.Key)
		if o.Size > most {
			most, req.InputObject = o.Size, o.Key
		}
	}
	if limit := s.maxJobs(); len(files) > limit {
		return nil, fmt.Errorf("this folder holds more than %d files, the most for one group: use subfolders, or put several files into one", limit)
	}
	if len(files) == 0 {
		return nil, errors.New("there are no files in this folder")
	}
	req.InputFolder, req.OutputFolder, req.OutputObject = in, out, groupResult(out, in, req.InputObject)
	return files, nil
}

// submitAll queues the jobs that prepare returns, as one group. All or none stay.
func (s *Server) submitAll(w http.ResponseWriter, r *http.Request, n int, prepare func(i int) (store.Job, error)) {
	// A closed page must not leave half a group behind.
	ctx := context.WithoutCancel(r.Context())
	var ids []int64
	for i := range n {
		j, err := prepare(i)
		var id int64
		if err == nil {
			id, err = s.Sched.CreateJob(ctx, j)
		}
		if err == nil {
			ids = append(ids, id)
			err = s.Sched.SetBatch(ctx, id, cmp.Or(j.BatchID, ids[0]))
		}
		if err != nil {
			for _, id := range ids {
				_ = s.Sched.Cancel(ctx, id)
			}
			fail(w, err)
			return
		}
	}
	reply(w, map[string]int64{"id": ids[0], "parts": int64(len(ids))})
}

func (s *Server) submitGroup(w http.ResponseWriter, r *http.Request, j store.Job, req SubmitRequest, files []string) {
	name := j.Name
	s.submitAll(w, r, len(files), func(i int) (store.Job, error) {
		j.InputObject, j.OutputObject = files[i], groupResult(req.OutputFolder, req.InputFolder, files[i])
		file := strings.TrimPrefix(files[i], req.InputFolder)
		if name != "" {
			file = name + ": " + file
		}
		j.Name = shorten(file, 100)
		j.InputKey = "in-" + Token()
		return j, s.Blobs.Put(j.InputKey, strings.NewReader(""))
	})
}

// shorten keeps at most n bytes without cutting a character in half.
func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n-3], "") + "…"
}

// cancelGroup stops what has not finished yet.
func (s *Server) cancelGroup(w http.ResponseWriter, r *http.Request) {
	parts, err := s.Sched.Batch(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	n := 0
	// The last ones first, so that no machine takes them in the meantime.
	for _, p := range slices.Backward(parts) {
		switch err := s.Sched.Cancel(r.Context(), p.ID); {
		case err == nil:
			n++
		case !errors.Is(err, store.ErrNotFound): // that one has just finished
			fail(w, err)
			return
		}
	}
	reply(w, map[string]int{"cancelled": n})
}

// retryGroup runs the files again whose job failed or was cancelled.
func (s *Server) retryGroup(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
		return
	}
	parts, err := s.Sched.Batch(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	var again []store.Job
	for _, p := range parts {
		if p.State != "failed" && p.State != "cancelled" {
			continue
		}
		j, err := s.Sched.Job(r.Context(), p.ID)
		if err != nil {
			fail(w, err)
			return
		}
		if j.InputObject == "" {
			http.Error(w, "only a group made from a folder can try its failed files again", http.StatusBadRequest)
			return
		}
		if why := s.notAgain(j); why != "" {
			http.Error(w, why, http.StatusBadRequest)
			return
		}
		again = append(again, j)
	}
	if len(again) == 0 {
		http.Error(w, "no file of this group has failed", http.StatusConflict)
		return
	}
	if err := s.room(r.Context(), u.ID, len(again)); err != nil {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	s.submitAll(w, r, len(again), func(i int) (store.Job, error) {
		again[i].CheckOf, again[i].Room = 0, s.maxJobs()
		return again[i], nil
	})
}
