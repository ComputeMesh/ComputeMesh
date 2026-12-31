// Package api is the HTTP interface for customers and agents.
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/blob"
	"computemesh/internal/firewall"
	"computemesh/internal/jobtypes"
	"computemesh/internal/names"
	"computemesh/internal/pki"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
	"computemesh/internal/web"
)

const urlTTL = 15 * time.Minute

// Images must be pinned: name@sha256:... or a local image ID sha256:...
var envVar = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=[^\x00]*$`)

var pinned = regexp.MustCompile(`^([a-z0-9][a-z0-9._/:-]*@)?sha256:[a-f0-9]{64}$`)

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// Probe asks a machine to time a connection; Probed is what it found.
type Probe struct {
	ID   int64  `json:"id"`
	Host string `json:"host"`
}

type Probed struct {
	ID int64 `json:"id"`
	MS int   `json:"ms"`
}

// The only files offered for download.
var agentBuild = regexp.MustCompile(`^(agent|mcp|mesh)-(darwin|linux)-(amd64|arm64)(\.json)?$`)

// Mailer sends one plain text message.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

type Server struct {
	NoSignup  bool   // the public registration form is turned off
	Mail      Mailer // nil when no mail server is set up
	PublicURL string // where people sign in, put in emails
	// SignalOnly keeps job data off this server: it only says what should run
	// where. Files move between the customer's storage and the machine.
	SignalOnly bool
	// Confidential allows sealed jobs and the machines that run them.
	Confidential bool
	Sched        scheduler.Scheduler
	// CA and AgentURL are set when the encrypted agent port is on.
	// StorageClient replaces the guarded client for customers' storage; tests only.
	StorageClient *http.Client
	relay         relay
	apps          apps
	doors         doorbell
	// AppsDomain is the host and port notebooks are served on, each under its
	// own name. Empty: notebooks are off.
	AppsDomain string
	AppsScheme string
	// Web names web apps in pods; nil: they are off.
	Web       *names.Zone
	Directory Directory // nil: company management is off
	MaxJobs   int       // unfinished jobs per account; 0: the default
	// ClientIPHeader names the header a proxy in front sets to the caller's address.
	ClientIPHeader string
	// ReachAny lets the port check connect to private addresses; tests only.
	ReachAny bool
	signups  limiter
	invites  limiter
	CA       *pki.CA
	AgentURL string
	Blobs    *blob.Store
	AdminKey string
	// AdminIPs are the addresses that may use AdminKey, besides this computer.
	// Empty: any address.
	AdminIPs []netip.Prefix
	SSO      *SSO     // nil when single sign-on is off
	Secret   []byte   // 32 bytes; encrypts stored GitHub tokens
	GitHub   string   // API base URL; empty means github.com
	GitLab   string   // address; empty means gitlab.com
	CIHosts  []string // self-hosted GitLab hosts allowed on private networks
}

type SubmitRequest struct {
	store.Job
	Type   string `json:"type"` // a ready-made job type; replaces image and command
	YAML   string `json:"yaml"` // a Kubernetes Job; replaces the other job fields
	From   int64  `json:"from"` // reuse this job's input when none is sent
	Input  []byte `json:"input"`
	Split  int    `json:"split"`  // run the input's lines as this many jobs
	Verify bool   `json:"verify"` // run again on another machine and compare
	// One job for each file in this folder of the account's storage.
	InputFolder  string `json:"input_folder"`
	OutputFolder string `json:"output_folder"`
}

type EnrollRequest struct {
	Token string `json:"token"`
	CSR   string `json:"csr,omitempty"` // asks for a machine certificate
	store.Node
}

type ClaimResponse struct {
	store.Lease
	InputURL  string `json:"input_url"`
	OutputURL string `json:"output_url"`
	ModelURL  string `json:"model_url,omitempty"`
	// Where the job's volume is read from and saved to.
	VolumeGet string `json:"volume_get,omitempty"`
	VolumePut string `json:"volume_put,omitempty"`
	// NoLogs tells the machine not to send what the job prints.
	NoLogs bool `json:"no_logs,omitempty"`
	// SSHPort is where the machine listens for a pod's owner.
	SSHPort int `json:"ssh_port,omitempty"`
	// WebHost is the name of the job's web app, WebCert the one the machine's
	// certificate is for.
	WebHost string `json:"web_host,omitempty"`
	WebCert string `json:"web_cert,omitempty"`
}

func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// joinCode is a short number that people compare on two screens.
func joinCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1e6))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%03d %03d", n.Int64()/1000, n.Int64()%1000)
}

// Hash is how node tokens are stored.
func Hash(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func equal(a, b string) bool { return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNoPrice), errors.Is(err, store.ErrSetPrice), errors.Is(err, store.ErrCheckFailed), errors.Is(err, store.ErrManyWatches), errors.Is(err, store.ErrNoTrial), errors.Is(err, store.ErrGone), errors.Is(err, store.ErrNoMachine), errors.Is(err, store.ErrNeedsAllow),
		errors.Is(err, store.ErrNotBookable), errors.Is(err, store.ErrBookHours), errors.Is(err, store.ErrBookingShort):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, store.ErrLeaseGone):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrStorageInUse):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrInUse), errors.Is(err, store.ErrOldAgent), errors.Is(err, store.ErrCannotFinish),
		errors.Is(err, store.ErrTrialDone), errors.Is(err, store.ErrTrialAgain), errors.Is(err, store.ErrTrialBusy), errors.Is(err, store.ErrTrialTerms):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrBookedThen), errors.Is(err, store.ErrFewFree), errors.Is(err, store.ErrNotTogether), errors.Is(err, store.ErrGroupSmall), errors.Is(err, store.ErrGroupBusy), errors.Is(err, store.ErrBookingOver), errors.Is(err, store.ErrBookedOut), errors.Is(err, store.ErrOfferOld),
		errors.Is(err, store.ErrOneTry), errors.Is(err, store.ErrOneRequest), errors.Is(err, store.ErrBuyerFunds), errors.Is(err, store.ErrOnDemandRuns),
		errors.Is(err, store.ErrPaidInFull), errors.Is(err, store.ErrEndsSooner), errors.Is(err, store.ErrNoticeGiven), errors.Is(err, store.ErrHasBooking), errors.Is(err, store.ErrBreaks):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrFunds), errors.Is(err, store.ErrBookFunds):
		http.Error(w, err.Error(), http.StatusPaymentRequired)
	case errors.Is(err, store.ErrRoom), errors.Is(err, store.ErrRequests):
		http.Error(w, err.Error(), http.StatusTooManyRequests)
	case store.BadValue(err):
		http.Error(w, "a value is too large, or holds a character that cannot be stored", http.StatusBadRequest)
	default:
		log.Print(err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeMax(w, r, v, 1<<20)
}

func decodeMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// adminFrom reports whether the operator's fixed key may be used from here.
func (s *Server) adminFrom(r *http.Request) bool {
	if len(s.AdminIPs) == 0 {
		return true
	}
	ip, err := netip.ParseAddr(s.caller(r))
	ip = ip.Unmap()
	return err == nil && (ip.IsLoopback() || slices.ContainsFunc(s.AdminIPs, func(p netip.Prefix) bool { return p.Contains(ip) }))
}

type userHandler func(http.ResponseWriter, *http.Request, store.User)

func (s *Server) user(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := bearer(r)
		u := store.User{Name: "Operator", Consumer: true, Provider: true}
		if !(equal(key, s.AdminKey) && s.adminFrom(r)) {
			var err error
			if s.SSO != nil && strings.Count(key, ".") == 2 {
				u, err = s.ssoUser(r.Context(), key)
			} else if u, err = s.Sched.UserByKey(r.Context(), Hash(key)); err == nil {
				u.Account, u.Consumer, u.Provider = u.Name, true, true
			} else if errors.Is(err, store.ErrNotFound) {
				if u, err = s.Sched.UserByAccessKey(r.Context(), Hash(key)); err == nil {
					if rule := keyRoles[u.KeyRole]; rule == nil || !rule.MatchString(r.Method+" "+r.URL.Path) {
						http.Error(w, "the role of this access key does not allow that", http.StatusForbidden)
						return
					}
				}
			}
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			} else if err != nil {
				fail(w, err)
				return
			}
		}
		if u.ID != nil {
			if off, err := s.Sched.Suspended(r.Context(), *u.ID); err != nil {
				fail(w, err)
				return
			} else if off {
				http.Error(w, "this account is suspended: contact your ComputeMesh operator", http.StatusForbidden)
				return
			}
		}
		s.audited(w, r, u, h)
	}
}

func (s *Server) consumer(h userHandler) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !u.Consumer {
			http.Error(w, "your account cannot deploy jobs", http.StatusForbidden)
			return
		}
		h(w, r, u)
	})
}

func (s *Server) provider(h userHandler) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !u.Provider {
			http.Error(w, "your account cannot share hardware", http.StatusForbidden)
			return
		}
		h(w, r, u)
	})
}

// owned also requires the job in the path to belong to the caller.
func (s *Server) owned(h http.HandlerFunc) http.HandlerFunc {
	return s.consumer(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
			fail(w, err)
			return
		}
		h(w, r)
	})
}

func (s *Server) node(h func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := s.Sched.NodeByToken(r.Context(), Hash(bearer(r)))
		// Agents delete their identity on 401, so only say it when it is true.
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		h(w, r, id)
	}
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/nodes/enroll", s.enroll)
	m.HandleFunc("POST /v1/nodes/{id}/heartbeat", s.node(s.heartbeat))
	m.HandleFunc("POST /v1/nodes/{id}/reached", s.node(s.reached))
	m.HandleFunc("POST /v1/nodes/{id}/checked", s.node(s.checked))
	m.HandleFunc("POST /v1/nodes/{id}/link", s.node(s.linkOpen))
	m.HandleFunc("POST /v1/nodes/{id}/links", s.node(s.linked))
	m.HandleFunc("POST /v1/groups", s.user(s.setGroup))
	m.HandleFunc("POST /v1/groups/check", s.user(s.checkGroup))
	m.HandleFunc("POST /v1/nodes/{id}/claim", s.node(s.claim))
	m.HandleFunc("POST /v1/leases/{id}/renew", s.node(s.renew))
	m.HandleFunc("POST /v1/leases/{id}/mesh", s.node(s.joinMesh))
	m.HandleFunc("POST /v1/leases/{id}/release", s.node(s.release))
	m.HandleFunc("POST /v1/leases/{id}/complete", s.node(s.complete))
	m.HandleFunc("POST /v1/jobs", s.consumer(s.submit))
	m.HandleFunc("POST /v1/clusters", s.consumer(s.createCluster))
	m.HandleFunc("GET /v1/jobs/{id}/kubeconfig", s.owned(s.kubeconfig))
	m.HandleFunc("GET /v1/jobs/{id}/connect", s.consumer(s.connect))
	m.HandleFunc("POST /v1/leases/{id}/kubeconfig", s.node(s.putKubeconfig))
	m.HandleFunc("POST /v1/leases/{id}/ssh", s.node(s.listening))
	m.HandleFunc("POST /v1/leases/{id}/certificate", s.node(s.webCertificate))
	m.HandleFunc("POST /v1/leases/{id}/web", s.node(s.webReady))
	m.HandleFunc("POST /v1/leases/{id}/visit", s.node(s.visit))
	m.HandleFunc("POST /v1/jobs/{id}/web", s.consumer(s.openWeb))
	m.HandleFunc("POST /v1/leases/{id}/evidence", s.node(s.putEvidence))
	m.HandleFunc("POST /v1/leases/{id}/key", s.node(s.wrappedKey))
	m.HandleFunc("GET /v1/jobs/{id}/evidence", s.owned(s.evidence))
	m.HandleFunc("POST /v1/jobs/{id}/key", s.owned(s.putKey))
	m.HandleFunc("POST /v1/nodes/{id}/clusters", s.provider(s.setClusters))
	m.HandleFunc("GET /v1/jobs/{id}", s.consumer(s.get))
	m.HandleFunc("POST /v1/jobs/{id}/rerun", s.owned(s.rerun))
	for _, method := range []string{"GET", "POST"} {
		m.HandleFunc(method+" /v1/endpoints/{id}/{path...}", s.owned(s.ask))
	}
	m.HandleFunc("POST /v1/jobs/{id}/open", s.consumer(s.openNotebook))
	m.HandleFunc("POST /v1/leases/{id}/tunnel/{conn}", s.node(s.tunnel))
	m.HandleFunc("POST /v1/leases/{id}/next", s.node(s.next))
	m.HandleFunc("POST /v1/leases/{id}/reply", s.node(s.takeReply))
	m.HandleFunc("POST /v1/leases/{id}/stream/{ask}", s.node(s.takeStream))
	m.HandleFunc("POST /v1/signup", s.signup)
	m.HandleFunc("POST /v1/invitation", s.invitation)
	m.HandleFunc("GET /v1/admin/signups", s.operator(s.listSignups))
	m.HandleFunc("POST /v1/admin/signups/{id}", s.operator(s.decideSignup))
	m.HandleFunc("GET /v1/admin/companies", s.operator(s.listCompanies))
	m.HandleFunc("POST /v1/admin/companies", s.operator(s.addCompany))
	m.HandleFunc("POST /v1/admin/companies/{name}", s.operator(s.suspendCompany))
	m.HandleFunc("GET /v1/team", s.team(s.listTeam))
	m.HandleFunc("POST /v1/team", s.team(s.addMember))
	m.HandleFunc("POST /v1/team/{member}", s.team(s.updateMember))
	m.HandleFunc("POST /v1/team/{member}/invite", s.team(s.resendInvite))
	m.HandleFunc("GET /v1/activity", s.user(s.activity))
	m.HandleFunc("POST /v1/export", s.user(s.export))
	m.HandleFunc("GET /v1/webhook", s.user(s.webhook))
	m.HandleFunc("POST /v1/webhook", s.user(s.webhook))
	m.HandleFunc("GET /v1/email", s.user(s.email))
	m.HandleFunc("POST /v1/email", s.user(s.email))
	m.HandleFunc("GET /metrics", s.user(s.metrics))
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("GET /v1/storage", s.consumer(s.getStorage))
	m.HandleFunc("POST /v1/storage", s.consumer(s.saveStorage))
	m.HandleFunc("POST /v1/storage/check", s.consumer(s.checkStorage))
	m.HandleFunc("DELETE /v1/storage", s.consumer(s.removeStorage))
	m.HandleFunc("GET /v1/storage/files", s.consumer(s.storageFiles))
	m.HandleFunc("GET /v1/batches/{id}/result", s.owned(s.batchResult))
	m.HandleFunc("POST /v1/batches/{id}/cancel", s.owned(s.cancelGroup))
	m.HandleFunc("POST /v1/batches/{id}/retry", s.consumer(s.retryGroup))
	m.HandleFunc("GET /v1/jobs/{id}/logs", s.owned(s.logs))
	m.HandleFunc("POST /v1/jobs/{id}/cancel", s.owned(s.cancel))
	m.HandleFunc("POST /v1/jobs/{id}/allow", s.owned(s.allow))
	m.HandleFunc("POST /v1/jobs/{id}/finish", s.owned(s.finish))
	m.HandleFunc("GET /v1/address", s.consumer(s.address))
	m.HandleFunc("GET /v1/jobs", s.consumer(s.listJobs))
	m.HandleFunc("GET /v1/nodes", s.user(s.listNodes))
	m.HandleFunc("GET /v1/auth-config", func(w http.ResponseWriter, _ *http.Request) {
		if s.SSO == nil {
			reply(w, map[string]string{})
			return
		}
		out := map[string]string{"issuer": s.SSO.Issuer, "client": s.SSO.Client}
		if s.Directory != nil && !s.NoSignup {
			out["signup"] = "1"
		}
		reply(w, out)
	})
	m.HandleFunc("GET /v1/me", s.user(s.me))
	m.HandleFunc("POST /v1/me/roles", s.user(s.chooseRoles))
	m.HandleFunc("POST /v1/nodes/{id}/access", s.provider(s.access))
	m.HandleFunc("POST /v1/nodes/{id}/partners", s.provider(s.partner))
	m.HandleFunc("GET /v1/latency", s.consumer(s.latencies))
	m.HandleFunc("POST /v1/latency", s.consumer(s.addTarget))
	m.HandleFunc("DELETE /v1/latency/{id}", s.consumer(s.removeTarget))
	m.HandleFunc("GET /v1/jobs/{id}/latency", s.consumer(s.jobLatency))
	m.HandleFunc("GET /v1/market", s.user(s.market))
	m.HandleFunc("GET /v1/notices", s.user(s.notices))
	m.HandleFunc("POST /v1/notices/read", s.user(s.readNotices))
	m.HandleFunc("POST /v1/prices/{id}/accept", s.consumer(s.acceptPrice))
	m.HandleFunc("POST /v1/market/listing", s.companyAdmin(s.listing))
	m.HandleFunc("POST /v1/market/profile", s.companyAdmin(s.profile))
	m.HandleFunc("POST /v1/market/profile/answer", s.companyAdmin(s.answerProfile))
	m.HandleFunc("POST /v1/admin/profiles/{id}", s.user(s.suggestProfile))
	m.HandleFunc("POST /v1/admin/profiles/{id}/answer", s.user(s.answerCompany))
	m.HandleFunc("POST /v1/market/logo", s.companyAdmin(s.setLogo))
	m.HandleFunc("POST /v1/market/logo/approve", s.user(s.approveLogo))
	m.HandleFunc("POST /v1/market/certificate", s.companyAdmin(s.setCertificate))
	m.HandleFunc("POST /v1/market/certificate/approve", s.user(s.approveCertificate))
	m.HandleFunc("GET /v1/logos/{hash}", s.user(s.logo))
	m.HandleFunc("POST /v1/market/requests", s.companyAdmin(s.request))
	m.HandleFunc("GET /v1/market/invitations", s.companyAdmin(s.companyInvites))
	m.HandleFunc("POST /v1/market/invitations", s.companyAdmin(s.inviteCompany))
	m.HandleFunc("POST /v1/market/invitations/{id}", s.companyAdmin(s.resendCompanyInvite))
	m.HandleFunc("DELETE /v1/market/invitations/{id}", s.companyAdmin(s.withdrawInvite))
	m.HandleFunc("POST /v1/market/incoming", s.companyAdmin(s.answer))
	m.HandleFunc("POST /v1/market/approve", s.user(s.approve))
	m.HandleFunc("POST /v1/nodes/{id}/remove", s.provider(s.removeNode))
	m.HandleFunc("POST /v1/nodes/{id}/block", s.user(s.blockNode))
	m.HandleFunc("POST /v1/nodes/{id}/verify", s.user(s.verifyPlace))
	m.HandleFunc("POST /v1/nodes/{id}/place", s.provider(s.place))
	m.HandleFunc("POST /v1/nodes/{id}/price", s.provider(s.price))
	m.HandleFunc("POST /v1/nodes/{id}/reclaim", s.provider(s.reclaim))
	m.HandleFunc("POST /v1/nodes/{id}/check", s.provider(s.checkReach))
	m.HandleFunc("GET /v1/nodes/{id}/load", s.provider(s.nodeLoad))
	m.HandleFunc("POST /v1/nodes/{id}/test", s.provider(s.askCheck))
	m.HandleFunc("POST /v1/nodes/{id}/maintenance", s.provider(s.maintenance))
	m.HandleFunc("GET /v1/watches", s.consumer(s.watches))
	m.HandleFunc("POST /v1/watches", s.consumer(s.addWatch))
	m.HandleFunc("DELETE /v1/watches/{id}", s.consumer(s.deleteWatch))
	m.HandleFunc("POST /v1/nodes/{id}/trials", s.provider(s.setTrials))
	m.HandleFunc("GET /v1/trials", s.consumer(s.trials))
	m.HandleFunc("POST /v1/trials", s.consumer(s.try))
	m.HandleFunc("GET /v1/bookings", s.user(s.bookings))
	m.HandleFunc("POST /v1/bookings", s.consumer(s.askBooking))
	m.HandleFunc("POST /v1/bookings/{id}/accept", s.user(s.acceptBooking))
	m.HandleFunc("POST /v1/bookings/{id}/decline", s.user(s.declineBooking))
	m.HandleFunc("POST /v1/bookings/{id}/end", s.user(s.endBooking))
	m.HandleFunc("POST /v1/nodes/{id}/booking", s.provider(s.setBooking))
	m.HandleFunc("POST /v1/nodes/{id}/pods", s.provider(s.pods))
	m.HandleFunc("GET /v1/capacity", s.consumer(s.capacity))
	m.HandleFunc("GET /v1/stats", s.user(s.stats))
	m.HandleFunc("GET /v1/billing", s.user(s.billing))
	m.HandleFunc("POST /v1/billing/credit", s.user(s.credit))
	m.HandleFunc("POST /v1/billing/warning", s.user(s.lowCredit))
	m.HandleFunc("POST /v1/billing/rules", s.user(s.billingRules))
	m.HandleFunc("GET /v1/status", s.status)
	m.HandleFunc("GET /status", statusPage)
	m.HandleFunc("POST /v1/admin/incidents", s.user(s.saveIncident))
	m.HandleFunc("DELETE /v1/admin/incidents/{id}", s.user(s.deleteIncident))
	m.HandleFunc("POST /v1/accounts", s.user(s.invite))
	m.HandleFunc("POST /v1/enroll-tokens", s.provider(s.enrollToken))
	m.HandleFunc("POST /v1/enroll-tokens/cancel", s.provider(s.cancelEnroll))
	m.HandleFunc("POST /v1/nodes/{id}/approve", s.provider(s.approveNode))
	m.HandleFunc("GET /v1/ci", s.ciManager(s.listCI))
	m.HandleFunc("POST /v1/ci", s.ciManager(s.connectCI))
	m.HandleFunc("DELETE /v1/ci/{id}", s.ciManager(s.disconnectCI))
	m.HandleFunc("GET /v1/ssh-keys", s.consumer(s.listSSHKeys))
	m.HandleFunc("POST /v1/ssh-keys", s.consumer(s.addSSHKey))
	m.HandleFunc("DELETE /v1/ssh-keys/{id}", s.consumer(s.deleteSSHKey))
	m.HandleFunc("GET /v1/keys", s.user(s.listKeys))
	m.HandleFunc("POST /v1/keys", s.user(s.createKey))
	m.HandleFunc("DELETE /v1/keys/{id}", s.user(s.revokeKey))
	m.HandleFunc("GET /v1/job-types", s.user(func(w http.ResponseWriter, _ *http.Request, _ store.User) {
		reply(w, jobtypes.All)
	}))
	m.HandleFunc("GET /import/{file}", s.importCluster)
	m.HandleFunc("GET /downloads/{name}", download)
	m.Handle("GET /", web.Handler(s.signOnOrigin()))
	m.Handle("GET /blobs/{key}", s.Blobs)
	m.Handle("PUT /blobs/{key}", s.Blobs)
	return m
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	var req EnrollRequest
	if !decode(w, r, &req) {
		return
	}
	var csr *x509.CertificateRequest
	if req.CSR != "" {
		var err error
		// Checked before the one-time token is spent.
		if s.CA == nil {
			err = errors.New("this server does not issue certificates")
		} else {
			csr, err = pki.Check([]byte(req.CSR))
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if req.Node.Confidential && !s.Confidential {
		http.Error(w, "confidential machines are not available on this server", http.StatusBadRequest)
		return
	}
	token := Token()
	req.JoinCode, req.JoinFrom = joinCode(), s.caller(r)
	id, err := s.Sched.Redeem(r.Context(), Hash(req.Token), req.Node, Hash(token))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "invalid, used or expired enrollment token", http.StatusUnauthorized)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"id": id, "token": token, "join_code": req.JoinCode}
	if csr != nil {
		cert, err := s.CA.Sign(csr, certName(id))
		if err != nil {
			fail(w, err)
			return
		}
		out["cert"], out["ca"] = string(cert), string(s.CA.PEM())
	}
	reply(w, out)
}

func (s *Server) nodeLoad(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.Loads(r.Context(), u, pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Paused bool     `json:"paused"`
		Images []string `json:"images"`
		PingMS int      `json:"ping_ms"`
		Probes []Probed `json:"probes"`
		Cloud  string   `json:"cloud"`
		// Absent from older agents.
		Hardware *string `json:"confidential_hw"`
		Volumes  bool    `json:"volumes"`
		SSH      bool    `json:"ssh"`      // its agent can listen for a pod
		Web      bool    `json:"web"`      // and for a web app
		Firewall bool    `json:"firewall"` // and keep out addresses a job does not allow
		Finishes bool    `json:"finishes"` // and end a pod early, saving its files
		Wires    bool    `json:"wires"`    // and connect jobs that work together
		GPU      *struct {
			Model string `json:"model"`
			MemMB int    `json:"mem_mb"`
		} `json:"gpu"`
		// Public addresses on the machine's own network cards. Absent from older agents.
		PublicIPs *[]string   `json:"public_ips"`
		HostSSH   bool        `json:"host_ssh"`
		Load      *store.Load `json:"load"` // about once a minute
	}
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.Heartbeat(r.Context(), node, req.Paused, req.Images, min(max(req.PingMS, 0), 60000)); err != nil {
		fail(w, err)
		return
	}
	if req.Load != nil {
		if err := s.Sched.SetLoad(r.Context(), node, *req.Load); err != nil {
			fail(w, err)
			return
		}
	}
	if country := regionCountry[req.Cloud]; country != "" {
		if err := s.Sched.SetCloud(r.Context(), node, req.Cloud, country); err != nil {
			fail(w, err)
			return
		}
	}
	if h := req.Hardware; h != nil && (*h == "" || *h == "sev-snp" || *h == "tdx") {
		if err := s.Sched.SetConfidentialHardware(r.Context(), node, *h); err != nil {
			fail(w, err)
			return
		}
	}
	if g := req.GPU; g != nil && len(g.Model) <= 80 && g.MemMB > 0 && g.MemMB <= 4<<20 {
		if err := s.Sched.SetGPU(r.Context(), node, g.Model, g.MemMB); err != nil {
			fail(w, err)
			return
		}
	}
	if err := s.Sched.SetVolumes(r.Context(), node, req.Volumes); err != nil {
		fail(w, err)
		return
	}
	if err := s.Sched.SetPods(r.Context(), node, req.SSH, req.Web); err != nil {
		fail(w, err)
		return
	}
	if err := s.Sched.SetFirewall(r.Context(), node, req.Firewall, req.Finishes, req.Wires); err != nil {
		fail(w, err)
		return
	}
	if req.PublicIPs != nil {
		ip, direct := s.seenAt(r, *req.PublicIPs)
		if err := s.Sched.SetNetwork(r.Context(), node, ip, direct, req.HostSSH); err != nil {
			fail(w, err)
			return
		}
	}
	check, err := s.Sched.ReachAsked(r.Context(), node)
	if err != nil {
		fail(w, err)
		return
	}
	for _, p := range req.Probes[:min(len(req.Probes), 10)] {
		if err := s.Sched.Measured(r.Context(), node, p.ID, min(max(p.MS, -1), 60000)); err != nil {
			fail(w, err)
			return
		}
	}
	due, err := s.Sched.Due(r.Context(), node)
	if err != nil {
		fail(w, err)
		return
	}
	ask := make([]Probe, len(due))
	for i, t := range due {
		ask[i] = Probe{t.ID, t.Host}
	}
	test, err := s.Sched.CheckDue(r.Context(), node)
	if err != nil {
		fail(w, err)
		return
	}
	link, err := s.linkOrder(r, node)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"probe": ask, "check": check, "test": test, "link": link})
}

func outputKey(lease int64) string { return "out-" + strconv.FormatInt(lease, 10) }

func (s *Server) claim(w http.ResponseWriter, r *http.Request, node int64) {
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	l, err := s.Sched.Claim(r.Context(), node)
	if errors.Is(err, store.ErrNoJob) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	in := s.Blobs.URL("GET", l.Job.InputKey, urlTTL)
	// Outlives the job; completion still requires a live lease.
	out := s.Blobs.URL("PUT", outputKey(l.ID), time.Duration(l.Job.TimeoutS)*time.Second+urlTTL)
	if l.Job.InputURL != "" {
		in = l.Job.InputURL
	}
	if l.Job.OutputURL != "" {
		out = l.Job.OutputURL
	}
	in, out = s.signStorage(r.Context(), l.Job, in, out)
	// No result is collected for a job that named no place for one.
	if s.SignalOnly && l.Job.OutputURL == "" && l.Job.OutputObject == "" {
		out = ""
	}
	l.Job.InputURL, l.Job.OutputURL = "", ""
	res := ClaimResponse{Lease: l, InputURL: in, OutputURL: out}
	if s.SignalOnly {
		j, err := s.Sched.Job(r.Context(), l.Job.ID)
		if err != nil {
			fail(w, err)
			return
		}
		res.NoLogs = !j.KeepLogs
	}
	if l.Job.Pod() {
		res.WebHost, res.WebCert = s.webNames(l.Job, node)
		if res.SSHPort, err = s.Sched.SSHPort(r.Context(), node); err != nil {
			fail(w, err)
			return
		}
	}
	if l.Job.ModelObject != "" {
		if b, err := s.bucket(r.Context(), l.Job.AccountID); err == nil {
			res.ModelURL = b.Link("GET", l.Job.ModelObject, urlTTL)
		}
	}
	if l.Job.Volume != "" {
		if b, err := s.bucket(r.Context(), l.Job.AccountID); err == nil {
			ttl := time.Duration(l.Job.TimeoutS)*time.Second + urlTTL
			res.VolumeGet, res.VolumePut = b.Link("GET", volumeKey(l.Job.Volume), ttl), b.Link("PUT", volumeKey(l.Job.Volume), ttl)
		}
	}
	reply(w, res)
}

var volumeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func volumeKey(name string) string { return "computemesh-volumes/" + name + ".tar.gz" }

func (s *Server) renew(w http.ResponseWriter, r *http.Request, node int64) {
	// Older agents send nothing.
	var req struct {
		Blocked []string `json:"blocked"` // addresses it did not let in
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.Renew(r.Context(), pathID(r), node); err != nil {
		fail(w, err)
		return
	}
	job, allowed, finish, err := s.Sched.Told(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	if len(req.Blocked) > 0 {
		s.doors.ring(job, req.Blocked)
	}
	// The agent warns a job whose machine is being reclaimed.
	at, err := s.Sched.ReclaimAt(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	res := map[string]any{"reclaim_at": at, "allow_ips": allowed, "finish": finish}
	if at != nil {
		res["ends_in"] = time.Until(*at).Seconds()
	}
	// The links a machine got at the start do not last as long as such a job.
	if long, err := s.Sched.LongJob(r.Context(), job); err != nil {
		fail(w, err)
		return
	} else if long {
		if j, err := s.Sched.Job(r.Context(), job); err == nil {
			if b, err := s.bucket(r.Context(), j.AccountID); err == nil {
				if j.Volume != "" {
					res["volume_put"] = b.Link("PUT", volumeKey(j.Volume), 24*time.Hour)
				}
				if j.OutputObject != "" {
					res["output_url"] = b.Link("PUT", j.OutputObject, 24*time.Hour)
				}
			}
		}
	}
	reply(w, res)
}

func (s *Server) release(w http.ResponseWriter, r *http.Request, node int64) {
	if err := s.Sched.Release(r.Context(), pathID(r), node); err != nil {
		fail(w, err)
	}
}

func (s *Server) complete(w http.ResponseWriter, r *http.Request, node int64) {
	var res scheduler.Result
	if !decodeMax(w, r, &res, 2<<20) {
		return
	}
	lease := pathID(r)
	key := outputKey(lease)
	if s.SignalOnly {
		// What a job prints may contain its data: it is kept only if asked for.
		res.Quiet, key = true, ""
	}
	if err := s.Sched.Complete(r.Context(), lease, node, res, key); err != nil {
		fail(w, err)
	}
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request, u store.User) {
	var req SubmitRequest
	limit := int64(140 << 20)
	if s.SignalOnly {
		limit = 2 << 20 // no files are sent here
	}
	if !decodeMax(w, r, &req, limit) {
		return
	}
	if len(req.Input) > blob.MaxSize {
		http.Error(w, "input is larger than 100 MB", http.StatusRequestEntityTooLarge)
		return
	}
	var files []string // of a job group
	if req.InputFolder != "" {
		if u.KeyRole != "" && u.KeyRole != "admin" && !strings.HasPrefix(req.InputFolder, keyInputs) {
			http.Error(w, "an access key can only read files in "+keyInputs+" of your storage", http.StatusForbidden)
			return
		}
		var err error
		if files, err = s.openGroup(r.Context(), u.ID, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	j := req.Job
	inURL, outURL := j.InputURL, j.OutputURL
	j.BatchID, j.CheckOf, j.Booking = 0, 0, 0
	target, name, public, standard := j.Target, strings.TrimSpace(j.Name), j.Public, j.AllowStandard
	maxPrice, network := j.MaxPrice, j.Network
	keepLogs, interruptible, gpuMem := j.KeepLogs, j.Interruptible || s.Sched.SpotOnly, j.GPUMemMB
	volume, sshKey := strings.TrimSpace(j.Volume), strings.TrimSpace(j.SSHKey)
	always, webPort := j.Always, j.WebPort
	allowIPs, keepModel := j.AllowIPs, j.KeepModel
	country, green, spread := j.Country, j.Green, j.Spread
	together := j.Nodes
	latencyTarget, maxLatency := j.LatencyTarget, j.MaxLatency
	if req.YAML != "" {
		var err error
		if j, err = parseManifest(req.YAML); err != nil {
			http.Error(w, "YAML: "+err.Error(), http.StatusBadRequest)
			return
		}
		req.Type = ""
		// The notebook is the one ready-made job that YAML can name, by its image.
		if j.Image == jobtypes.NotebookImage {
			req.Type = "notebook"
		}
	}
	j.AccountID = u.ID
	j.Target = target
	j.Spread = spread
	j.Nodes, j.TeamNode = together, 0
	if j.Nodes == 1 {
		j.Nodes = 0
	}
	j.Public = public
	j.AllowStandard = standard
	j.MaxPrice = maxPrice
	j.Country, j.Green = country, green
	j.LatencyTarget, j.MaxLatency = latencyTarget, min(max(maxLatency, 0), 60000)
	if j.LatencyTarget != 0 {
		if ok, err := s.Sched.OwnsTarget(r.Context(), u.ID, j.LatencyTarget); err != nil {
			fail(w, err)
			return
		} else if !ok {
			http.Error(w, "unknown place to measure latency from", http.StatusBadRequest)
			return
		}
	}
	if country != "" && !countryCode.MatchString(country) {
		http.Error(w, "the country must be a two-letter code", http.StatusBadRequest)
		return
	}
	j.Network, j.KeepLogs, j.Interruptible, j.GPUMemMB = network, keepLogs, interruptible, gpuMem
	j.Volume, j.SSHKey, j.WebPort = volume, sshKey, webPort
	allowIPs, err := firewall.Clean(allowIPs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(allowIPs) > 0 && !j.Pod() {
		http.Error(w, "allowed addresses are for jobs with SSH or a web app", http.StatusBadRequest)
		return
	}
	j.AllowIPs = allowIPs
	j.Always, j.Restarts = always, 0
	// A restarted job needs files that do not expire, so none from storage.
	if always && (!network || j.InputURL != "" || j.OutputURL != "" || j.InputObject != "" || j.OutputObject != "" || req.Endpoint > 0 || j.Endpoint > 0) {
		http.Error(w, "an always-on agent needs network access, and cannot use storage files or serve requests", http.StatusBadRequest)
		return
	}
	if network && u.KeyRole != "" && u.KeyRole != "admin" {
		http.Error(w, "an access key cannot give a job network access", http.StatusForbidden)
		return
	}
	if network {
		// The job reaches whatever the machine can reach, so only someone who
		// manages the machines may start one, and only with a machine to run it.
		if u.Company && !u.CompanyAdmin && !u.Admin() {
			http.Error(w, "only a company admin can give a job network access", http.StatusForbidden)
			return
		}
		own, err := s.Sched.Nodes(r.Context(), u)
		if err != nil {
			fail(w, err)
			return
		}
		if len(own) == 0 {
			http.Error(w, "a job with network access needs a machine of your own: add one under Hardware", http.StatusBadRequest)
			return
		}
	}
	if maxPrice < 0 || maxPrice > store.MaxPrice {
		http.Error(w, "highest price is out of range", http.StatusBadRequest)
		return
	}
	if name != "" {
		j.Name = name
	}
	var fits store.Node // the chosen machine's size
	booked := false     // by the caller, who may use it as long as the booking lasts
	if target != 0 {
		// The caller's own machines, or a partner's that is online, can be chosen.
		nodes, err := s.Sched.Nodes(r.Context(), u)
		if err != nil {
			fail(w, err)
			return
		}
		i := slices.IndexFunc(nodes, func(n store.NodeSummary) bool {
			return n.ID == target && n.Blocked == "" && n.RemoveAt == nil && (!u.Admin() || n.Operator)
		})
		needsAllow := false
		if i >= 0 {
			j.Arch, fits, needsAllow = nodes[i].Arch, nodes[i].Node, nodes[i].RequireAllow
		} else {
			var offers []store.Offer
			if s.Sched.Share {
				if offers, err = s.Sched.Offers(r.Context(), u); err != nil {
					fail(w, err)
					return
				}
			}
			i = slices.IndexFunc(offers, func(o store.Offer) bool { return o.Partner && o.ID == target && (o.EndsAt == nil || o.Mine != 0) })
			if i < 0 {
				http.Error(w, "that machine is not available to you: it may be offline, not shared or have no price yet", http.StatusBadRequest)
				return
			}
			booked = offers[i].Mine != 0
			// A shell, a web app or a volume belongs to one machine.
			j.Spread = j.Spread && booked && volume == "" && sshKey == "" && webPort == 0
			if offers[i].SpotOnly && !j.Interruptible && !booked {
				http.Error(w, "that machine takes Spot jobs only: choose Spot", http.StatusBadRequest)
				return
			}
			if offers[i].Standard && !j.AllowStandard {
				http.Error(w, `that machine is Standard (gVisor): choose "Standard or better"`, http.StatusBadRequest)
				return
			}
			if j.Network {
				http.Error(w, "jobs with network access run only on your own machines", http.StatusBadRequest)
				return
			}
			o := offers[i]
			j.Arch, fits, needsAllow = o.Arch, store.Node{CPU: o.CPU, MemMB: o.MemMB, DiskMB: o.DiskMB, GPUs: o.GPUs}, o.RequireAllow
		}
		if needsAllow && j.Pod() && len(j.AllowIPs) == 0 {
			fail(w, store.ErrNeedsAllow)
			return
		}
	}
	approved, app := false, 0 // app is the port of a job type that is a web app
	if req.Type != "" {
		t, ok := jobtypes.Find(req.Type)
		if !ok {
			http.Error(w, "unknown job type", http.StatusBadRequest)
			return
		}
		if t.ID == jobtypes.SQL && !slices.ContainsFunc(j.Env, func(e string) bool { return strings.HasPrefix(e, "SQL=") && strings.TrimSpace(e[4:]) != "" }) {
			http.Error(w, "give the query in env, such as \"SQL=SELECT count(*) FROM input\"", http.StatusBadRequest)
			return
		}
		j.Image, j.Command, approved = t.ImageName(), []string{"sh", "-c", t.Command}, true
		j.GPUs = max(j.GPUs, t.GPUs)
		if j.Name == "" {
			j.Name = t.Name
		}
		j.MemMB = max(j.MemMB, t.MemMB)
		if app = t.Port; app > 0 {
			req.Endpoint = app
		}
	}
	if !approved && !pinned.MatchString(j.Image) {
		http.Error(w, "give the image with its digest, such as alpine@sha256:… and 64 characters, so that it is always the same one. This shows it: docker buildx imagetools inspect NAME:TAG", http.StatusBadRequest)
		return
	}
	if j.CPU < 1 || j.MemMB < 16 || j.DiskMB < 1 ||
		j.TimeoutS < 1 || j.TimeoutS > 86400 && !booked || j.TimeoutS > 366*86400 || j.GPUs < 0 || j.GPUMemMB < 0 || j.Arch == "" ||
		max(j.CPU, j.MemMB, j.DiskMB, j.GPUs, j.GPUMemMB) > math.MaxInt32 {
		http.Error(w, "CPU, memory, disk and time must be positive, and not larger than any machine", http.StatusBadRequest)
		return
	}
	// A job that can never fit would wait for ever.
	if target != 0 && (j.CPU > fits.CPU || j.MemMB > fits.MemMB || j.DiskMB > fits.DiskMB || j.GPUs > fits.GPUs) {
		http.Error(w, fmt.Sprintf("too big for that machine: it offers %d CPU, %d MB memory, %d MB disk and %d GPUs",
			fits.CPU, fits.MemMB, fits.DiskMB, fits.GPUs), http.StatusBadRequest)
		return
	}
	if len(j.Env) > 50 || slices.ContainsFunc(j.Env, func(e string) bool { return !envVar.MatchString(e) }) {
		http.Error(w, "environment variables must be KEY=VALUE, at most 50", http.StatusBadRequest)
		return
	}
	if len(j.Name) > 100 {
		http.Error(w, "name is longer than 100 characters", http.StatusBadRequest)
		return
	}
	j.InputURL, j.OutputURL = inURL, outURL
	j.InputObject, j.OutputObject = strings.TrimSpace(req.InputObject), strings.TrimSpace(req.OutputObject)
	j.ModelObject, j.ModelID = strings.TrimSpace(req.ModelObject), ""
	j.KeepModel = keepModel && j.ModelObject != ""
	j.Endpoint = req.Endpoint
	if u.KeyRole != "" {
		if u.KeyRole != "admin" && (!inFolder(j.InputObject, keyInputs) || !inFolder(j.OutputObject, keyResults) || j.ModelObject != "") {
			http.Error(w, "an access key can only read files in "+keyInputs+" of your storage, and write results to "+keyResults, http.StatusForbidden)
			return
		}
		// A signal-only server keeps no results, so they go to the storage.
		if s.SignalOnly && j.OutputObject == "" && outURL == "" {
			if _, err := s.Sched.StorageOf(r.Context(), u.ID); err == nil {
				j.OutputObject = keyResults + Token()[:12] + "/result"
			} else if !errors.Is(err, store.ErrNotFound) {
				fail(w, err)
				return
			}
		}
	}
	if j.Endpoint < 0 || j.Endpoint > 65535 || (j.Endpoint > 0 && ((req.Type != "" && app == 0) || req.Split > 1 || req.Verify || network || j.Cluster)) {
		http.Error(w, "an endpoint runs your own image, and cannot be split, checked or given network access", http.StatusBadRequest)
		return
	}
	stored := j.InputObject != "" || j.OutputObject != "" || j.ModelObject != ""
	if stored && (req.Split > 1 || req.Verify || inURL != "" || outURL != "" || len(req.Input) > 0 || j.Cluster || len(j.InputObject) > 900 || len(j.OutputObject) > 900) {
		http.Error(w, "choose a file from your storage, or upload one, not both", http.StatusBadRequest)
		return
	}
	if stored {
		if err := s.useStorage(r.Context(), &j); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// The disk may have grown to fit the file.
		if target != 0 && j.DiskMB > fits.DiskMB {
			http.Error(w, "that machine's disk is too small for this file", http.StatusBadRequest)
			return
		}
	}
	external := inURL != "" || outURL != "" || stored
	if j.SSHKey != "" {
		if j.SSHKey, _, err = readSSHKey(j.SSHKey); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if j.WebPort != 0 {
		switch {
		case s.Web == nil:
			http.Error(w, "web apps are not set up on this server", http.StatusBadRequest)
			return
		case j.WebPort < 1024 || j.WebPort > 65535:
			http.Error(w, "the web app's port must be from 1024 to 65535", http.StatusBadRequest)
			return
		}
	}
	if j.Pod() {
		if j.Cluster || j.Endpoint > 0 || req.Split > 1 || req.Verify || always {
			http.Error(w, "a pod cannot also be a cluster, an endpoint, split, checked or always on", http.StatusBadRequest)
			return
		}
	}
	if j.Confidential {
		if err := s.checkConfidential(j, req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if j.Volume != "" {
		switch {
		case !volumeName.MatchString(j.Volume):
			http.Error(w, "a volume name is up to 40 lower-case letters, digits and dashes", http.StatusBadRequest)
			return
		case j.Cluster || req.Split > 1 || req.Verify:
			http.Error(w, "a volume cannot be used with a cluster, splitting or checking", http.StatusBadRequest)
			return
		case u.KeyRole != "" && u.KeyRole != "admin":
			http.Error(w, "this access key cannot use volumes", http.StatusForbidden)
			return
		}
		if _, err := s.bucket(r.Context(), j.AccountID); err != nil {
			http.Error(w, "a volume is kept in your storage: connect it first, on the Storage page", http.StatusBadRequest)
			return
		}
	}
	if s.SignalOnly {
		switch {
		case len(req.Input) > 0 || req.From != 0 || req.Split > 1 || req.Verify:
			http.Error(w, "job data does not pass through this server: use a file in your storage or an input link", http.StatusBadRequest)
			return
		case j.Endpoint > 0:
			http.Error(w, "notebooks and model endpoints are off: their traffic would pass through this server", http.StatusBadRequest)
			return
		}
	}
	switch {
	case !storageLink(inURL) || !storageLink(outURL):
		http.Error(w, "storage links must be https addresses without a user name or password", http.StatusBadRequest)
		return
	case inURL != "" && len(req.Input) > 0:
		http.Error(w, "give either a file or an input link, not both", http.StatusBadRequest)
		return
	case req.Split < 0 || req.Split > maxParts:
		http.Error(w, fmt.Sprintf("a job can be split into at most %d parts", maxParts), http.StatusBadRequest)
		return
	case (req.Split > 1 || req.Verify) && (external || network):
		http.Error(w, "splitting and checking work only with an uploaded file, and without network access", http.StatusBadRequest)
		return
	case req.Split > 1 && (req.Verify || target != 0 || !lineTypes[req.Type]):
		http.Error(w, "splitting works for line-based job types, on any available machine, without checking", http.StatusBadRequest)
		return
	case req.Verify && target != 0:
		http.Error(w, "checking needs any available machine, so a second one can be used", http.StatusBadRequest)
		return
	}
	if j.Nodes != 0 {
		if err := checkTeam(j, req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	more := max(req.Split, len(files), j.Nodes, 1)
	if req.Verify {
		more = 2
	}
	if err := s.room(r.Context(), u.ID, more); err != nil {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	j.Room = s.maxJobs() // checked again for each job as it is stored
	j.InputKey = "in-" + Token()
	if len(files) > 0 {
		s.submitGroup(w, r, j, req, files)
		return
	}
	if req.Split > 1 {
		s.submitParts(w, r, j, req)
		return
	}
	if req.From != 0 && len(req.Input) == 0 {
		// Inputs are never changed, so jobs can share one.
		if err := s.Sched.Owns(r.Context(), u, req.From); err != nil {
			fail(w, err)
			return
		}
		old, err := s.Sched.Job(r.Context(), req.From)
		if err != nil {
			fail(w, err)
			return
		}
		j.InputKey = old.InputKey
	} else if err := s.Blobs.Put(j.InputKey, strings.NewReader(string(req.Input))); err != nil {
		fail(w, err)
		return
	}
	if j.Nodes > 1 {
		s.submitTeam(w, r, j)
		return
	}
	id, err := s.Sched.CreateJob(r.Context(), j)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]int64{"id": id}
	if req.Verify {
		j.CheckOf, j.Name = id, strings.TrimSpace("check of #"+strconv.FormatInt(id, 10)+" "+j.Name)
		if out["check"], err = s.Sched.CreateJob(r.Context(), j); err != nil {
			// Do not run half of what was asked for.
			_ = s.Sched.Cancel(r.Context(), id)
			fail(w, err)
			return
		}
	}
	reply(w, out)
}

// submitParts queues one job for each part of the input. All or none run.
func (s *Server) submitParts(w http.ResponseWriter, r *http.Request, j store.Job, req SubmitRequest) {
	input := req.Input
	if req.From != 0 && len(input) == 0 {
		http.Error(w, "choose the input file again to split it", http.StatusBadRequest)
		return
	}
	parts, err := split(input, req.Split, headerTypes[req.Type])
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	name := j.Name
	s.submitAll(w, r, len(parts), func(i int) (store.Job, error) {
		j.InputKey = "in-" + Token()
		j.Name = strings.TrimSpace(fmt.Sprintf("%s (part %d of %d)", name, i+1, len(parts)))
		return j, s.Blobs.Put(j.InputKey, strings.NewReader(string(parts[i])))
	})
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
		return
	}
	j, err := s.Sched.Job(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	attempts, err := s.Sched.Attempts(r.Context(), j.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if j.Network {
		j.Env = nil // keys and CI tokens are not for reading back
	}
	erased := envErased(j)
	if erased || u.KeyRole == "viewer" { // they often hold passwords
		j.Env = nil
	}
	if j.EndsAt, err = s.Sched.JobEnds(r.Context(), j.ID); err != nil {
		fail(w, err)
		return
	}
	why, err := s.Sched.Waiting(r.Context(), []int64{j.ID})
	if err != nil {
		fail(w, err)
		return
	}
	j.Waiting = why[j.ID]
	res := struct {
		store.Job
		History   []store.Attempt `json:"history"`
		Type      string          `json:"type,omitempty"`
		OutputURL string          `json:"output_url,omitempty"`
		External  bool            `json:"external,omitempty"` // files stay in the customer's storage
		Parts     []store.Part    `json:"parts,omitempty"`
		Check     *Check          `json:"check,omitempty"`
		EnvErased bool            `json:"env_erased,omitempty"`
		Blocked   []turnedAway    `json:"blocked,omitempty"` // addresses not let in lately
	}{Blocked: s.doors.rung(j.ID, j.AllowIPs), EnvErased: erased, Job: j, History: attempts, External: j.OutputURL != "", Check: s.check(r, j)}
	// A result in connected storage can be fetched with a fresh link.
	if j.OutputObject != "" && j.State == "succeeded" {
		if b, err := s.bucket(r.Context(), j.AccountID); err == nil {
			res.OutputURL = b.Link("GET", j.OutputObject, urlTTL)
		}
	}
	// The links give access to the customer's files.
	res.Job.InputURL = ""
	if j.BatchID != 0 {
		if res.Parts, err = s.Sched.Batch(r.Context(), j.BatchID); err != nil {
			fail(w, err)
			return
		}
	}
	for _, t := range jobtypes.All {
		if j.Image == t.ImageName() && len(j.Command) == 3 && j.Command[2] == t.Command {
			res.Type = t.ID
		}
	}
	res.Job.OutputURL = ""
	if j.State == "succeeded" && j.OutputKey != "" {
		res.OutputURL = s.Blobs.URL("GET", j.OutputKey, urlTTL)
	}
	reply(w, res)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	j, err := s.Sched.Job(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(j.Logs))
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	if err := s.Sched.Cancel(r.Context(), pathID(r)); err != nil {
		fail(w, err)
	}
}

const pageSize = 25

// page reads ?page=N, counted from 1. Without it, the newest 100 are returned.
func page(r *http.Request) (limit, offset int) {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		return 100, 0
	}
	return pageSize, (min(n, 1_000_000) - 1) * pageSize
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request, u store.User) {
	f := store.JobFilter{State: r.URL.Query().Get("state"), Query: r.URL.Query().Get("q")}
	f.Limit, f.Offset = page(r)
	jobs, counts, err := s.Sched.Jobs(r.Context(), u, f)
	if err != nil {
		fail(w, err)
		return
	}
	ids := make([]int64, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	why, err := s.Sched.Waiting(r.Context(), ids)
	if err != nil {
		fail(w, err)
		return
	}
	for i := range jobs {
		jobs[i].Waiting = why[jobs[i].ID]
	}
	// The body stays a plain list; the totals go beside it.
	header, err := json.Marshal(counts)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("X-Counts", string(header))
	reply(w, jobs)
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.NameAdder(r.Context(), u); err != nil {
		fail(w, err)
		return
	}
	nodes, err := s.Sched.Nodes(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	for i := range nodes {
		nodes[i].Shared = s.Sched.Share && (nodes[i].Isolated || nodes[i].Sandboxed) && !nodes[i].Private && (nodes[i].Operator || len(nodes[i].Partners) > 0 || s.Sched.Community)
	}
	reply(w, nodes)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u store.User) {
	var pricing *store.Pricing // none: nothing is billed
	if s.Sched.Pricing != nil {
		p, err := s.Sched.Rules(r.Context(), s.Sched.DB)
		if err != nil {
			fail(w, err)
			return
		}
		pricing = &p
	}
	reply(w, map[string]any{"name": u.Name, "account": u.Account, "full_name": u.FullName, "email": u.Email, "company": u.Company, "company_admin": u.CompanyAdmin, "admin": u.Admin(),
		"consumer": u.Consumer, "provider": u.Provider, "pricing": pricing, "community": s.Sched.Community, "directory": s.Directory != nil, "key_role": u.KeyRole, "signal_only": s.SignalOnly, "confidential": s.Confidential, "web_apps": s.Web != nil, "on_demand": !s.Sched.SpotOnly, "group_port": GroupPort})
}

// invite creates an account. The key is shown once and only its hash is kept.
func (s *Server) invite(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		http.Error(w, "name must be 1 to 100 characters", http.StatusBadRequest)
		return
	}
	key := Token()
	if err := s.Sched.CreateAccount(r.Context(), name, Hash(key)); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]string{"key": key})
}

func (s *Server) enrollToken(w http.ResponseWriter, r *http.Request, u store.User) {
	req := struct {
		Count int `json:"count"`
		// The same for all of them.
		Group    string `json:"group"`
		NodeType string `json:"node_type"`
	}{Count: 1}
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	if req.Count < 1 || req.Count > store.MaxEnroll {
		http.Error(w, fmt.Sprintf("choose 1 to %d machines", store.MaxEnroll), http.StatusBadRequest)
		return
	}
	if req.Group = strings.TrimSpace(req.Group); !shortName(req.Group) {
		http.Error(w, "a group name has at most 40 characters", http.StatusBadRequest)
		return
	}
	var ok bool
	if req.NodeType, ok = tagList(req.NodeType); !ok {
		http.Error(w, badTags, http.StatusBadRequest)
		return
	}
	token := Token()
	if err := s.Sched.CreateEnrollToken(r.Context(), u, Hash(token), req.Count, req.Group, req.NodeType); err != nil {
		fail(w, err)
		return
	}
	out := map[string]string{"token": token}
	if s.CA != nil {
		out["agent_url"], out["ca_hash"] = s.AgentURL, s.CA.Hash()
	}
	reply(w, out)
}

func (s *Server) cancelEnroll(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.CancelEnrollToken(r.Context(), u, Hash(req.Token)); err != nil {
		fail(w, err)
	}
}

func (s *Server) approveNode(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.KeyRole != "" { // so a leaked key or a misled assistant cannot let a machine in
		http.Error(w, "a person has to approve a machine, signed in to the web app", http.StatusForbidden)
		return
	}
	if err := s.Sched.ApproveNode(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}

// envErased says the job had variables, removed when it ended.
func envErased(j store.Job) bool { return len(j.Env) == 1 && j.Env[0] == store.Erased }

// notAgain says why a job cannot run again as it is; "" if it can.
func (s *Server) notAgain(j store.Job) string {
	if j.Nodes > 1 {
		return store.ErrTeamEnded.Error()
	}
	if j.Cluster {
		return "rent a new cluster from the Marketplace"
	}
	if j.Confidential {
		return "run a confidential job again with the mesh command, which has its key"
	}
	if j.Network {
		return "a job with network access cannot be run again: its keys are not kept. Clone it and enter them, or restart a CI build from GitHub or GitLab"
	}
	if s.SignalOnly && j.OutputKey != "" {
		return "this job's files passed through the server: deploy it again with your own storage"
	}
	if envErased(j) {
		return "the environment variables were erased when the job ended: clone it and enter them again"
	}
	if j.InputURL != "" || j.OutputURL != "" {
		return "the storage links were erased when the job ended: deploy it again with new ones"
	}
	return ""
}

// rerun queues an identical copy that stays with the original owner.
func (s *Server) rerun(w http.ResponseWriter, r *http.Request) {
	j, err := s.Sched.Job(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	if why := s.notAgain(j); why != "" {
		http.Error(w, why, http.StatusBadRequest)
		return
	}
	// A file of a group stays in it, so that the group can still become complete.
	group := int64(0)
	if j.InputObject != "" {
		group = j.BatchID
	}
	j.BatchID, j.CheckOf, j.Room = 0, 0, s.maxJobs()
	id, err := s.Sched.CreateJob(r.Context(), j)
	if err == nil && group != 0 {
		err = s.Sched.SetBatch(r.Context(), id, group)
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]int64{"id": id})
}

func (s *Server) signOnOrigin() string {
	if s.SSO == nil {
		return ""
	}
	u, err := url.Parse(s.SSO.Issuer)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *Server) billing(w http.ResponseWriter, r *http.Request, u store.User) {
	limit, offset := page(r)
	b, err := s.Sched.Billing(r.Context(), u, limit, offset)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, b)
}

// credit records money the operator received outside ComputeMesh.
func (s *Server) credit(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		Account int64 `json:"account"`
		Amount  int64 `json:"amount"` // millionths of a euro
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Amount == 0 || req.Amount > 1e12 || req.Amount < -1e12 {
		http.Error(w, "amount is out of range", http.StatusBadRequest)
		return
	}
	if err := s.Sched.Credit(r.Context(), req.Account, req.Amount); err != nil {
		fail(w, err)
	}
}

// billingRules sets the platform fee and how time is billed, for new jobs and bookings.
func (s *Server) billingRules(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var p store.Pricing
	if !decode(w, r, &p) {
		return
	}
	unit := map[int64]string{1: "second", 60: "started minute", 3600: "started hour"}[p.Unit]
	if s.Sched.Pricing == nil || unit == "" || p.FeePercent < 0 || p.FeePercent > 50 || p.Least < 0 || p.Least > 3600 || p.Least%60 != 0 {
		http.Error(w, "choose a fee from 0 to 50%, a second, minute or hour, and at most 60 whole minutes as the shortest time", http.StatusBadRequest)
		return
	}
	text := "Billed per " + unit
	if p.Least > p.Unit {
		text += fmt.Sprintf(", at least %d min", p.Least/60)
	}
	text += fmt.Sprintf(". The platform fee is %d%% of each charge. This holds for new jobs and bookings. Those agreed before keep their rules.", p.FeePercent)
	if err := s.Sched.SetRules(r.Context(), p, text); err != nil {
		fail(w, err)
	}
}

// chooseRoles lets a person with their own account decide how they use ComputeMesh.
// Company roles are not self-service: they control the company's money and machines.
func (s *Server) chooseRoles(w http.ResponseWriter, r *http.Request, u store.User) {
	// Only sign-on users have an email; API key accounts always have both roles.
	if u.Admin() || u.Company || u.Email == "" || !(u.Consumer || u.Provider) {
		http.Error(w, "your roles are set by the operator", http.StatusForbidden)
		return
	}
	var req struct {
		Consumer bool `json:"consumer"`
		Provider bool `json:"provider"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Consumer && !req.Provider {
		http.Error(w, "choose at least one", http.StatusBadRequest)
		return
	}
	if err := s.Sched.ChooseRoles(r.Context(), *u.ID, req.Consumer, req.Provider); err != nil {
		fail(w, err)
	}
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request, u store.User) {
	zone := r.URL.Query().Get("tz")
	if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
		zone = ""
	}
	if zone == "" {
		zone = "UTC"
	}
	days, err := s.Sched.Stats(r.Context(), u, zone)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, days)
}

func (s *Server) capacity(w http.ResponseWriter, r *http.Request, u store.User) {
	offers := []store.Offer{}
	if s.Sched.Share {
		var err error
		if offers, err = s.Sched.Offers(r.Context(), u); err != nil {
			fail(w, err)
			return
		}
		if !s.Sched.Community {
			// Those of one listed company can be looked at before asking for access.
			// Only when asked for: open browsers load this list every few seconds.
			look, _ := strconv.ParseInt(r.URL.Query().Get("company"), 10, 64)
			offers = slices.DeleteFunc(offers, func(o store.Offer) bool { return !o.Partner && (o.Owner == 0 || o.Owner != look) })
		}
	}
	reply(w, offers)
}

func (s *Server) price(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Price int64  `json:"price"`
		Spot  *int64 `json:"spot_price"` // for interruptible jobs; 0 is the normal price
		// SpotOnly takes no other jobs from partners. Absent: unchanged.
		SpotOnly *bool `json:"spot_only"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Price < 0 || req.Price > store.MaxPrice || req.Spot != nil && (*req.Spot < 0 || *req.Spot > req.Price) {
		http.Error(w, "price is out of range", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetPrice(r.Context(), u, pathID(r), req.Price); err != nil {
		fail(w, err)
		return
	}
	if req.Spot != nil {
		if err := s.Sched.SetSpotPrice(r.Context(), u, pathID(r), *req.Spot); err != nil {
			fail(w, err)
			return
		}
	}
	if req.SpotOnly != nil {
		if err := s.Sched.SetSpotOnly(r.Context(), u, pathID(r), *req.SpotOnly); err != nil {
			fail(w, err)
		}
	}
}

// A name or address a person types after "ssh pod@": nothing a shell would read.
var sshHostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// pods is where the owner says how a pod on their machine is reached, and
// whether partners may open shells here. An empty host offers no SSH.
func (s *Server) pods(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		On   bool   `json:"on"`
		Host string `json:"host"`
		Port int    `json:"port"`
		// Every job must say which addresses may connect. Absent: unchanged.
		RequireAllow *bool `json:"require_allow"`
	}
	if !decode(w, r, &req) {
		return
	}
	host := strings.TrimSpace(req.Host)
	switch {
	case host == "":
		req.Port, req.On = 0, false
	case net.ParseIP(host) == nil && !sshHostName.MatchString(host):
		http.Error(w, "the address must be an IP address or a host name", http.StatusBadRequest)
		return
	case req.Port < 1024 || req.Port > 65535:
		http.Error(w, "the port must be from 1024 to 65535", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetSSH(r.Context(), u, pathID(r), host, req.Port, req.On, req.RequireAllow); err != nil {
		fail(w, err)
	}
}

// listening is a machine saying its pod can be reached, and with which key.
func (s *Server) listening(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		HostKey string `json:"host_key"`
	}
	if !decode(w, r, &req) {
		return
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(req.HostKey))
	if err != nil {
		http.Error(w, "bad host key", http.StatusBadRequest)
		return
	}
	err = s.Sched.PodListening(r.Context(), pathID(r), node, ssh.FingerprintSHA256(key))
	// The owner may connect at once, without waiting for the next check-in.
	if err == nil {
		err = s.Sched.Renew(r.Context(), pathID(r), node)
	}
	if err != nil {
		fail(w, err)
	}
}

// reclaim takes a machine back after a notice period, or gives it back to sharing.
func (s *Server) reclaim(w http.ResponseWriter, r *http.Request, u store.User) {
	req := struct {
		Minutes int  `json:"minutes"`
		Cancel  bool `json:"cancel"`
		Break   bool `json:"break_booking"` // yes, although the machine is booked
	}{Minutes: int(store.TakeBackNotice.Minutes())}
	if !decode(w, r, &req) {
		return
	}
	notice := time.Duration(req.Minutes) * time.Minute
	if req.Cancel {
		notice = -1
	} else if req.Minutes < 2 || req.Minutes > 60 {
		http.Error(w, "the notice is 2 to 60 minutes", http.StatusBadRequest)
		return
	}
	if !req.Cancel && !s.mayBreak(w, r, u, false, req.Break) {
		return
	}
	if err := s.Sched.Reclaim(r.Context(), u, pathID(r), notice); err != nil {
		fail(w, err)
	}
}

func (s *Server) access(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Private bool `json:"private"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.SetPrivate(r.Context(), u, pathID(r), req.Private); err != nil {
		fail(w, err)
	}
}

var companyName = regexp.MustCompile(`^[^/]{1,100}$`)

// partner stops sharing with a company. Starting it goes through the
// marketplace, where the owner accepts.
func (s *Server) partner(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Company string `json:"company"`
		Add     bool   `json:"add"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !companyName.MatchString(req.Company) {
		http.Error(w, "company name is missing or not valid", http.StatusBadRequest)
		return
	}
	if req.Add {
		http.Error(w, "a partnership starts when the machine's owner accepts a request in the Marketplace", http.StatusForbidden)
		return
	}
	if err := s.Sched.RemovePartner(r.Context(), u, pathID(r), req.Company); err != nil {
		fail(w, err)
	}
}

// blockNode is the operator's brake on a machine that misbehaves.
func (s *Server) blockNode(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	var req struct {
		Reason string `json:"reason"` // empty lets the machine back
	}
	if !decode(w, r, &req) {
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 200 {
		http.Error(w, "give a reason of at most 200 characters", http.StatusBadRequest)
		return
	}
	if err := s.Sched.BlockNode(r.Context(), pathID(r), reason); err != nil {
		fail(w, err)
	}
}

// place lets a machine's owner say where it is and what powers it.
func (s *Server) place(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Country string `json:"country"`
		Green   bool   `json:"green"`
		Probes  *bool  `json:"probes"`
		// Left as it is when absent.
		NodeType *string `json:"node_type"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.NodeType != nil {
		tags, ok := tagList(*req.NodeType)
		if !ok {
			http.Error(w, badTags, http.StatusBadRequest)
			return
		}
		req.NodeType = &tags
	}
	if req.Country != "" && !countryCode.MatchString(req.Country) {
		http.Error(w, "the country must be a two-letter code", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetPlace(r.Context(), u, pathID(r), req.Country, req.Green, req.Probes == nil || *req.Probes, req.NodeType); err != nil {
		fail(w, err)
	}
}

// verifyPlace records that the operator has checked where a machine is.
func (s *Server) verifyPlace(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	var req struct {
		Verified bool `json:"verified"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.VerifyPlace(r.Context(), pathID(r), req.Verified); err != nil {
		fail(w, err)
	}
}

// removeNode takes a machine out for good after the notice, or keeps it after all.
func (s *Server) removeNode(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Cancel bool `json:"cancel"`
		Break  bool `json:"break_booking"`
	}
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	notice := store.TakeBackNotice
	if req.Cancel {
		notice = -1
	}
	if !req.Cancel && !s.mayBreak(w, r, u, true, req.Break) {
		return
	}
	if err := s.Sched.RemoveNode(r.Context(), u, pathID(r), notice); err != nil {
		fail(w, err)
	}
}

// download serves the agent and tool builds.
func download(w http.ResponseWriter, r *http.Request) {
	if name := r.PathValue("name"); agentBuild.MatchString(name) {
		http.ServeFile(w, r, "bin/dist/"+name)
	} else {
		http.NotFound(w, r)
	}
}
