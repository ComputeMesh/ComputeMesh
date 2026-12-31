package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/guest"
	"computemesh/internal/jobtypes"
	"computemesh/internal/pki"
	"computemesh/internal/runtime"
	"computemesh/internal/store"
	"computemesh/tools"
)

type config struct {
	Server string `json:"server"`
	ID     int64  `json:"id"`
	Token  string `json:"token"`
	// Set when the server's encrypted agent port is used.
	CA   string `json:"ca,omitempty"`
	Cert string `json:"cert,omitempty"`
	Key  string `json:"key,omitempty"`
	// Images are the ready-made job images here. Machines added before this
	// was recorded have none, which the server reads as "not known".
	Images *[]string `json:"images,omitempty"`
	// Schedule is kept so a restart does not widen the hours.
	Schedule string `json:"schedule"`
	// Runtime is what the server was told at enrollment. It must not weaken later.
	Runtime string `json:"runtime"`
	Context string `json:"context,omitempty"` // Kubernetes only
	// Sandbox is the RuntimeClass the cluster was shared with. Kubernetes only.
	Sandbox string `json:"sandbox,omitempty"`
	// JoinCode is shown once, for the person who approves this machine.
	JoinCode string `json:"join_code,omitempty"`
}

func main() {
	// Inside a Firecracker microVM this program is the one that runs the job.
	if os.Getpid() == 1 && os.Args[0] == "/.mesh/init" {
		guest.MicroVM()
	}
	// Or it makes the network card of a job: see runtime.Wire.
	if len(os.Args) > 1 && os.Args[1] == "wire" {
		if err := runtime.RunWire(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	server := flag.String("server", "http://127.0.0.1:8080", "API address")
	caHash := flag.String("ca-hash", "", "fingerprint of the server's certificate authority, for an https agent port")
	jobTypes := flag.Bool("job-types", false, "build the ready-made job images, with their models, on this machine")
	preload := flag.String("preload", "", "images to download ahead of time, comma separated, pinned by digest")
	enroll := flag.String("enroll", "", "one-time enrollment token")
	cpu := flag.Int("cpu", 0, "most CPUs to offer (0: half)")
	mem := flag.Int("mem", 0, "most memory to offer, MB (0: half)")
	disk := flag.Int("disk", 0, "most disk to offer, MB (0: half of free, up to 50 GB)")
	gpus := flag.Int("gpu", -1, "NVIDIA GPUs to offer (-1: all, Linux with -runtime docker only)")
	all := flag.Bool("all", false, "offer all CPUs and memory, not half, where -cpu and -mem do not say less")
	schedule := flag.String("schedule", "", `hours to run, for example "22-7"`)
	kind := flag.String("runtime", "", `"vm", "firecracker", "confidential", "gvisor", "docker" or "k8s" (default: the strongest this machine can run)`)
	kube := flag.String("context", "", "kubeconfig context of the cluster, for -runtime k8s")
	green := flag.Bool("green", false, "say that this machine runs on renewable energy")
	homeDir := flag.String("home", "", "where this agent keeps its identity (default ~/.computemesh)")
	connectOnly := flag.Bool("connect-only", false, "add this machine, then exit (used by the installer)")
	flag.Parse()

	userHome, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	home := filepath.Join(userHome, ".computemesh")
	// Where the install script puts Lima.
	os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Join(home, "lima", "bin"))
	switch {
	case *homeDir != "":
		home = *homeDir
	case *kind == "k8s":
		// A cluster has its own identity, so this computer can also be added.
		home = filepath.Join(home, "k8s-"+filepath.Base(*kube))
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(home, "agent.json")

	if *enroll != "" {
		if *kind == "" {
			*kind = detectRuntime()
		}
		// GPUs cannot be passed into the VM.
		if goruntime.GOOS != "linux" || (*kind != "docker" && *kind != "gvisor") {
			if *gpus > 0 {
				log.Fatal("-gpu needs Linux with Docker (-runtime docker or gvisor)")
			}
			*gpus = 0
		}
		if *all && *cpu == 0 {
			*cpu = everything
		}
		if *all && *mem == 0 {
			*mem = everything
		}
		// Check before registering, so a broken machine is never listed.
		if *kind == "gvisor" {
			if err := (runtime.Docker{Sandbox: "runsc"}).Verify(context.Background()); err != nil {
				log.Fatal(err)
			}
		}
		if *kind == "firecracker" {
			log.Print("starting a test microVM")
			if err := (runtime.Firecracker{Dir: filepath.Join(home, "fc")}).Verify(context.Background()); err != nil {
				log.Fatal(err)
			}
		}
		if *kind == "confidential" {
			if err := checkConfidential(context.Background(), filepath.Join(home, "confidential")); err != nil {
				log.Fatal(err)
			}
		}
		// A cluster can be shared only if its sandbox and network block are real.
		sandbox := ""
		if *kind == "k8s" {
			k := runtime.Kube{Context: *kube, Sandbox: "gvisor"}
			if err := k.Prepare(context.Background()); err != nil {
				log.Fatal(err)
			}
			if err := k.Verify(context.Background()); err != nil {
				log.Printf("adding the cluster for your own jobs only, not for partners: %v", err)
			} else {
				sandbox = k.Sandbox
			}
		}
		host, _ := os.Hostname()
		arch := goruntime.GOARCH
		if *kind == "k8s" {
			node, err := runtime.Kube{Context: *kube}.Largest(context.Background())
			if err != nil {
				log.Fatal(err)
			}
			*cpu, *mem, *disk = clusterOffer(node, *cpu, *mem, *disk)
			*gpus, arch = 0, node.Arch
		} else {
			*cpu, *mem, *disk, *gpus = realCapacity(home, *cpu, *mem, *disk, *gpus)
			// Offer a GPU to the sandbox only if the sandbox can really use it.
			if *kind == "gvisor" && *gpus > 0 {
				if err := (runtime.Docker{Sandbox: "runsc"}).VerifyGPU(context.Background()); err != nil {
					log.Printf("offering no GPU: %v", err)
					*gpus = 0
				}
			}
		}
		var csr, key []byte
		if *caHash != "" {
			// A token or key must never travel unencrypted once a pin is given.
			if !strings.HasPrefix(*server, "https://") {
				log.Fatal("-ca-hash needs an https -server address")
			}
			if csr, key, err = pki.Request(); err != nil {
				log.Fatal(err)
			}
			agent.Secure(pki.Pinned(*caHash))
		}
		body, _ := json.Marshal(api.EnrollRequest{Token: *enroll, CSR: string(csr), Node: store.Node{
			Owner: host, Arch: arch, CPU: *cpu, MemMB: *mem, DiskMB: *disk, Schedule: *schedule, GPUs: *gpus, Isolated: *kind == "vm" || *kind == "firecracker" || *kind == "confidential", BatchOnly: *kind == "k8s" || *kind == "firecracker" || *kind == "confidential", Confidential: *kind == "confidential", Sandboxed: *kind == "gvisor" || sandbox != "", Green: *green}})
		res, err := agent.HTTP.Post(*server+"/v1/nodes/enroll", "application/json", bytes.NewReader(body))
		if err != nil {
			log.Fatal(err)
		}
		defer res.Body.Close()
		cfg := config{Server: *server, Schedule: *schedule, Runtime: *kind, Context: *kube, Sandbox: sandbox, Key: string(key), Images: &[]string{}}
		if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&cfg) != nil {
			log.Fatal("enrollment failed: ", res.Status)
		}
		access := "it can be shared, because each job runs in its own VM"
		switch *kind {
		case "vm":
		case "firecracker":
			access = "it can be shared: each job runs in its own microVM. It runs batch jobs only"
		case "confidential":
			access = "it can be shared: each job runs in an encrypted virtual machine that you cannot look into. It runs confidential jobs only"
		case "gvisor":
			access = "it can be shared at the Standard level: each job runs under gVisor"
		case "k8s":
			access = "private: it runs only your own jobs"
			if sandbox != "" {
				access = "it can be shared at the Standard level: each job runs under gVisor"
			}
		default:
			access = "private: it runs only your own jobs, because there is no VM or gVisor"
		}
		log.Printf("connected: offering %d CPUs, %d MB memory, %d MB disk, %d GPUs; %s", *cpu, *mem, *disk, *gpus, access)
		if cfg.JoinCode != "" {
			log.Printf("ONE STEP IS LEFT: open Hardware in the web app and approve this machine if it shows the same number:\n\n    +-----------+\n    |  %s  |\n    +-----------+\n\n", cfg.JoinCode)
			cfg.JoinCode = ""
		}
		data, _ := json.Marshal(cfg)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			log.Fatal(err)
		}
	}

	if *connectOnly {
		return
	}

	var cfg config
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// Exit cleanly, so a service does not restart a machine that was removed.
		log.Print("not enrolled: run with -enroll TOKEN")
		return
	}
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		log.Fatal("not enrolled: run with -enroll TOKEN")
	}
	if *schedule != "" {
		cfg.Schedule = *schedule
	}
	enrolled := cfg.Runtime
	if enrolled == "" { // enrolled by an older agent
		enrolled = "docker"
		if goruntime.GOOS == "darwin" {
			enrolled = "vm"
		}
	}
	if *kind == "" {
		*kind = enrolled
	}
	if enrolled == "vm" && *kind != "vm" {
		log.Fatal("this machine was added as a VM machine; add it again to use another runtime")
	}
	if enrolled == "gvisor" && *kind != "gvisor" && *kind != "vm" {
		log.Fatal("this machine was added as a gVisor machine; add it again to use another runtime")
	}
	if enrolled == "firecracker" && *kind != "firecracker" {
		log.Fatal("this machine was added as a microVM machine; add it again to use another runtime")
	}
	if (enrolled == "confidential") != (*kind == "confidential") {
		log.Fatal("a confidential machine cannot change its runtime; add it again")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var rt runtime.Runtime
	switch *kind {
	case "vm":
		log.Print("preparing the VM image (a few minutes the first time)")
		vm := runtime.VM{}
		if err := vm.Prepare(ctx); err != nil {
			log.Fatal(err)
		}
		rt = vm
	case "firecracker":
		fc := runtime.Firecracker{Dir: filepath.Join(home, "fc")}
		if err := fc.Prepare(ctx); err != nil {
			log.Fatal(err)
		}
		rt = fc
	case "confidential":
		c := runtime.Confidential{Dir: filepath.Join(home, "confidential")}
		if err := c.Prepare(ctx); err != nil {
			log.Fatal(err)
		}
		rt = c
	case "docker":
		rt = runtime.Docker{}
	case "gvisor":
		d := runtime.Docker{Sandbox: "runsc"}
		if err := d.Verify(ctx); err != nil {
			log.Fatal(err)
		}
		rt = d
	case "k8s":
		if *kube != "" {
			cfg.Context = *kube
		}
		k := runtime.Kube{Context: cfg.Context, Sandbox: cfg.Sandbox}
		if err := k.Prepare(ctx); err != nil {
			log.Fatal(err)
		}
		// The server offers this machine to others, so the sandbox must still hold.
		if k.Sandbox != "" {
			if err := k.Verify(ctx); err != nil {
				log.Fatal("this cluster was shared, but its sandbox no longer checks out: ", err)
			}
		}
		rt = k
	default:
		log.Fatalf("unknown runtime %q", *kind)
	}
	if cfg.Cert != "" {
		if err := renewCertificate(&cfg, path); err != nil {
			log.Print("could not renew the certificate, keeping the current one: ", err)
		}
		conf, err := pki.Client([]byte(cfg.CA), []byte(cfg.Cert), []byte(cfg.Key))
		if err != nil {
			log.Fatal(err)
		}
		agent.Secure(conf)
	}
	a := &agent.Agent{Server: cfg.Server, ID: cfg.ID, Token: cfg.Token, Home: home,
		Runtime: rt, Interval: 10 * time.Second, Schedule: cfg.Schedule, CheckImage: runtime.CheckImage, Places: agent.Places}
	if cfg.Images != nil {
		a.SetImages(*cfg.Images)
	}
	// Only a machine that offers its cards says what they are.
	if gpuCount() > 0 {
		a.GPU, a.CheckImage = agent.DetectGPU(ctx), runtime.CheckImageGPU
	}
	// Private addresses the owner lets customers' storage links reach.
	if hosts := os.Getenv("MESH_STORAGE_ALLOW_HOSTS"); hosts != "" {
		a.StorageHosts = strings.Split(strings.ToLower(hosts), ",")
	}
	a.TryWire(ctx)
	builds, pull, err := jobImages(rt, *jobTypes, *preload)
	if err != nil {
		log.Fatal(err)
	}
	remember := func(built []string) { // so a restart without the flag still reports them
		a.SetImages(built)
		cfg.Images = &built
		if data, err := json.Marshal(cfg); err == nil {
			if err := os.WriteFile(path, data, 0o600); err != nil {
				log.Print(err)
			}
		}
	}
	if len(builds) > 0 {
		log.Print("preparing the job images (several minutes the first time)")
	}
	const unprepared = "could not prepare images, so ready-made jobs may not run here: %v"
	switch cache := rt.(type) {
	case runtime.Docker:
		// The machine is online meanwhile and takes the jobs it has the image for.
		if len(builds) > 0 {
			a.SetImages([]string{})
		}
		go func() {
			built := []string{}
			for _, b := range builds {
				if err := cache.Cache(ctx, []runtime.Build{b}, nil); err != nil {
					log.Printf(unprepared, err)
					break
				}
				built = append(built, b.Image)
				a.SetImages(slices.Clone(built))
			}
			if len(builds) > 0 && ctx.Err() == nil {
				remember(built)
				log.Printf("%d of %d job images are ready", len(built), len(builds))
			}
			if err := cache.Cache(ctx, nil, pull); err != nil {
				log.Printf("could not download images ahead of time: %v", err)
			}
		}()
	case interface {
		Cache(context.Context, []runtime.Build, []string) error
	}:
		if err := cache.Cache(ctx, builds, pull); err != nil {
			log.Printf(unprepared, err)
		} else if len(builds) > 0 {
			built := []string{}
			for _, b := range builds {
				built = append(built, b.Image)
			}
			remember(built)
		}
	}
	if a.CloudRegion = agent.Cloud(ctx); a.CloudRegion != "" {
		log.Print("cloud region: ", a.CloudRegion)
	}
	log.Printf("agent running as node %d", cfg.ID)
	ctx, restart := context.WithCancel(ctx)
	defer restart()
	updated := false
	a.Idle = idle(&cfg, path, func() { updated = true; restart() })
	err = a.Run(ctx)
	if updated {
		log.Print("updated: restarting")
		os.Exit(3) // not zero, so the service starts the new program
	}
	if err != nil {
		// The token is dead: delete it rather than leave a secret behind.
		if rmErr := os.Remove(path); rmErr != nil {
			log.Print(rmErr)
		}
		// A clean exit: the service must not restart it.
		log.Printf("%v; stopped all work and deleted its identity. Add it again to reconnect.", err)
	}
}

// jobImages lists what to prepare ahead of time: the ready-made job images to
// build, and the owner's own choice to download.
func jobImages(rt runtime.Runtime, jobTypes bool, preload string) (builds []runtime.Build, pull []string, err error) {
	for _, image := range strings.Split(preload, ",") {
		if image = strings.TrimSpace(image); image != "" {
			pull = append(pull, image)
		}
	}
	if !jobTypes {
		return nil, pull, nil
	}
	add := func(image string, files fs.FS, folder string) {
		sub, e := fs.Sub(files, folder)
		builds, err = append(builds, runtime.Build{Image: image, Files: sub}), errors.Join(err, e)
	}
	add(jobtypes.Image, tools.Jobs, ".")
	add(jobtypes.ExtraImage, tools.Extra, "extra") // after Image, which it extends
	add(jobtypes.HaystackImage, tools.Haystack, "haystack")
	add(jobtypes.DataImage, tools.Data, "data")
	add(jobtypes.NotebookImage, tools.Notebook, "notebook")
	if _, docker := rt.(runtime.Docker); docker && gpuCount() > 0 {
		add(jobtypes.GPUImage, tools.GPU, "gpu")
	}
	return builds, pull, err
}
