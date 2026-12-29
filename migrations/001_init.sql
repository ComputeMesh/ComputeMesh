CREATE TABLE IF NOT EXISTS nodes (
  id             bigserial PRIMARY KEY,
  owner          text NOT NULL,
  token_hash     text NOT NULL UNIQUE,
  trust_level    text NOT NULL DEFAULT 'community',
  arch           text NOT NULL,
  cpu            int  NOT NULL,
  mem_mb         int  NOT NULL,
  disk_mb        int  NOT NULL,
  schedule       text NOT NULL DEFAULT '',
  last_heartbeat timestamptz,
  paused         boolean NOT NULL DEFAULT false
);
CREATE TABLE IF NOT EXISTS jobs (
  id           bigserial PRIMARY KEY,
  image        text NOT NULL,
  command      text[] NOT NULL DEFAULT '{}',
  cpu          int  NOT NULL,
  mem_mb       int  NOT NULL,
  disk_mb      int  NOT NULL,
  timeout_s    int  NOT NULL,
  arch         text NOT NULL,
  input_key    text NOT NULL,
  output_key   text NOT NULL DEFAULT '',
  logs         text NOT NULL DEFAULT '',
  state        text NOT NULL DEFAULT 'pending'
               CHECK (state IN ('pending','assigned','running','succeeded','failed','cancelled')),
  attempts     int  NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS leases (
  id      bigserial PRIMARY KEY,
  job_id  bigint NOT NULL REFERENCES jobs,
  node_id bigint NOT NULL REFERENCES nodes,
  expiry  timestamptz NOT NULL,
  active  boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX IF NOT EXISTS one_active_lease ON leases (job_id) WHERE active;
CREATE TABLE IF NOT EXISTS usage (
  lease_id bigint PRIMARY KEY REFERENCES leases,
  job_id   bigint NOT NULL REFERENCES jobs,
  seconds  double precision NOT NULL,
  cpu      int NOT NULL,
  mem_mb   int NOT NULL,
  status   text NOT NULL
);
CREATE TABLE IF NOT EXISTS accounts (
  id       bigserial PRIMARY KEY,
  name     text NOT NULL,
  key_hash text NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS enroll_tokens (
  token_hash text PRIMARY KEY,
  account_id bigint REFERENCES accounts,
  expiry     timestamptz NOT NULL
);
-- NULL account_id means the operator.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS account_id bigint REFERENCES accounts;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS account_id bigint REFERENCES accounts;
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS gpus int NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS gpus int NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS env text[] NOT NULL DEFAULT '{}';
-- NULL means any machine that fits.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS target_node bigint REFERENCES nodes;
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS name text NOT NULL DEFAULT '';
-- Added without a default first so older leases show no time instead of a wrong one.
ALTER TABLE leases ADD COLUMN IF NOT EXISTS started_at timestamptz;
ALTER TABLE leases ALTER COLUMN started_at SET DEFAULT now();
ALTER TABLE leases ADD COLUMN IF NOT EXISTS ended_at timestamptz;
ALTER TABLE leases ADD COLUMN IF NOT EXISTS outcome text;
-- Accounts may come from single sign-on instead of an API key.
ALTER TABLE accounts ALTER COLUMN key_hash DROP NOT NULL;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS external_id text UNIQUE;
-- Only nodes that run each job in a VM may take other accounts' jobs.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS isolated boolean NOT NULL DEFAULT false;
-- Money is in millionths of a euro. A NULL rate means the job is free.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS rate bigint;
-- A balance is the sum of an account's rows. NULL account_id is the platform.
CREATE TABLE IF NOT EXISTS ledger (
  id         bigserial PRIMARY KEY,
  account_id bigint REFERENCES accounts,
  job_id     bigint REFERENCES jobs,
  lease_id   bigint REFERENCES leases,
  kind       text NOT NULL CHECK (kind IN ('credit','charge','earning','fee')),
  amount     bigint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS one_entry_per_lease ON ledger (lease_id, kind);
-- What a person chose in Settings. NULL means the roles from sign-on. Never set for companies.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS consumer boolean;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS provider boolean;
-- The owner can keep a VM machine for their own jobs.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS private boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS public boolean NOT NULL DEFAULT false;
-- The owner's machines take this company's jobs. The operator adds these after both agree.
CREATE TABLE IF NOT EXISTS partners (
  owner   bigint NOT NULL REFERENCES accounts,
  company text NOT NULL,
  PRIMARY KEY (owner, company)
);
-- A request is a partnership the owner has not accepted yet.
ALTER TABLE partners ADD COLUMN IF NOT EXISTS accepted boolean NOT NULL DEFAULT true;
-- Companies are listed only when they ask to be and the operator approves.
CREATE TABLE IF NOT EXISTS listings (
  account_id bigint PRIMARY KEY REFERENCES accounts,
  about      text NOT NULL DEFAULT '',
  listed     boolean NOT NULL DEFAULT false,
  approved   boolean NOT NULL DEFAULT false
);
-- Machines no longer need approval.
ALTER TABLE nodes DROP COLUMN IF EXISTS approved;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS removed boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS added_by text NOT NULL DEFAULT '';
ALTER TABLE enroll_tokens ADD COLUMN IF NOT EXISTS created_by text NOT NULL DEFAULT '';
-- Isolation levels: "isolated" nodes use a VM per job, "sandboxed" ones gVisor.
-- Other companies' jobs use a sandboxed node only when the job allows it.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS sandboxed boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS allow_standard boolean NOT NULL DEFAULT false;
-- Providers may set an hourly price per machine (0: the standard rate by job size).
-- A job locks the most it will pay per hour; a lease records what it does pay.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS price bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS price_cap bigint;
ALTER TABLE leases ADD COLUMN IF NOT EXISTS rate bigint;
-- CI builds need the network, so they run only on the account's own machines.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS network boolean NOT NULL DEFAULT false;
ALTER TABLE accounts DROP COLUMN IF EXISTS ci_key_hash;
-- Repositories watched for CI builds. The token is encrypted by the server.
CREATE TABLE IF NOT EXISTS ci_connections (
  id         bigserial PRIMARY KEY,
  account_id bigint REFERENCES accounts,
  repo       text NOT NULL,
  token      bytea NOT NULL,
  cpu        int NOT NULL,
  mem_mb     int NOT NULL,
  arch       text NOT NULL,
  builds     int NOT NULL DEFAULT 0,
  error      text NOT NULL DEFAULT '',
  checked_at timestamptz
);
-- GitLab connections also keep the runner registered for the project.
ALTER TABLE ci_connections ADD COLUMN IF NOT EXISTS provider text NOT NULL DEFAULT 'github';
ALTER TABLE ci_connections ADD COLUMN IF NOT EXISTS runner bytea;
DROP INDEX IF EXISTS ci_repo;
DROP INDEX IF EXISTS ci_repo_provider;
ALTER TABLE ci_connections ADD COLUMN IF NOT EXISTS url text NOT NULL DEFAULT ''; -- self-hosted GitLab
CREATE UNIQUE INDEX IF NOT EXISTS ci_repo_url ON ci_connections ((COALESCE(account_id, 0)), provider, url, repo);
-- Keys for tools such as AI assistants. A NULL account is the operator.
CREATE TABLE IF NOT EXISTS access_keys (
  id         bigserial PRIMARY KEY,
  account_id bigint REFERENCES accounts,
  name       text NOT NULL,
  created_by text NOT NULL,
  key_hash   text NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now(),
  used_at    timestamptz
);
-- What a key may do, and what its creator could do when it was made.
ALTER TABLE access_keys ADD COLUMN IF NOT EXISTS role text NOT NULL DEFAULT 'jobs';
ALTER TABLE access_keys ADD COLUMN IF NOT EXISTS consumer boolean NOT NULL DEFAULT true;
ALTER TABLE access_keys ADD COLUMN IF NOT EXISTS provider boolean NOT NULL DEFAULT false;
-- Variables given to a job are erased once it is over.
CREATE OR REPLACE FUNCTION forget_job_keys() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN
	IF cardinality(NEW.env) > 0 THEN NEW.env := ARRAY['erased']; END IF;
	RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS forget_job_keys ON jobs;
CREATE TRIGGER forget_job_keys BEFORE UPDATE OF state ON jobs FOR EACH ROW
	WHEN (NEW.state IN ('succeeded','failed','cancelled')) EXECUTE FUNCTION forget_job_keys();
-- Kubernetes clusters rented on a machine: a job that runs until released.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS clusters boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS cluster boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS kubeconfig bytea;
CREATE OR REPLACE FUNCTION forget_kubeconfig() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN NEW.kubeconfig := NULL; RETURN NEW; END $$;
DROP TRIGGER IF EXISTS forget_kubeconfig ON jobs;
CREATE TRIGGER forget_kubeconfig BEFORE UPDATE OF state ON jobs FOR EACH ROW
	WHEN (NEW.state <> 'running') EXECUTE FUNCTION forget_kubeconfig();
-- Files in the customer's own storage, reached through links they signed.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS input_url text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS output_url text NOT NULL DEFAULT '';
-- A job split into parts: every part names the first one.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS batch_id bigint;
-- A second run of a job on another machine, to compare results.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS check_of bigint;
-- Ready-made job images a machine holds; NULL when its agent does not say.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS images text[];
-- The links give access to the customer's files, so they go when the job does.
CREATE OR REPLACE FUNCTION forget_storage_links() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN
	IF NEW.input_url <> '' THEN NEW.input_url := 'erased'; END IF;
	IF NEW.output_url <> '' THEN NEW.output_url := 'erased'; END IF;
	RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS forget_storage_links ON jobs;
CREATE TRIGGER forget_storage_links BEFORE UPDATE OF state ON jobs FOR EACH ROW
	WHEN (NEW.state IN ('succeeded','failed','cancelled')) EXECUTE FUNCTION forget_storage_links();
-- An account's own bucket. A NULL account is the operator. The secret is encrypted.
CREATE TABLE IF NOT EXISTS storage (
  account_id bigint REFERENCES accounts,
  endpoint   text NOT NULL,
  region     text NOT NULL,
  bucket     text NOT NULL,
  access_key text NOT NULL,
  secret     bytea NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS storage_account ON storage ((COALESCE(account_id, 0)));
-- File names in that bucket; links to them are signed only when a machine asks.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS input_object text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS output_object text NOT NULL DEFAULT '';
-- Who changed what. A NULL account is the operator.
CREATE TABLE IF NOT EXISTS audit (
  id         bigserial PRIMARY KEY,
  account_id bigint REFERENCES accounts,
  actor      text NOT NULL,
  action     text NOT NULL,
  at         timestamptz NOT NULL DEFAULT now()
);
-- Where an account wants to hear about its jobs and machines.
CREATE TABLE IF NOT EXISTS webhooks (
  account_id bigint REFERENCES accounts,
  url        bytea NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS webhook_account ON webhooks ((COALESCE(account_id, 0)));
-- Jobs that existed before notifications count as already told.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS notified boolean NOT NULL DEFAULT true;
ALTER TABLE jobs ALTER COLUMN notified SET DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS told_offline boolean NOT NULL DEFAULT false;
-- A model file from the account's storage, kept on the machine between jobs.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS model_object text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS model_id text NOT NULL DEFAULT '';
-- A job that keeps running and answers requests on this port; 0 is an ordinary job.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS endpoint integer NOT NULL DEFAULT 0;
-- A suspended company can do nothing; its data stays.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS suspended boolean NOT NULL DEFAULT false;
-- People removed from their company, refused at once even with a live token.
CREATE TABLE IF NOT EXISTS blocked_users (subject text PRIMARY KEY);
-- Companies asking to join, until the operator decides.
CREATE TABLE IF NOT EXISTS signups (
  id         bigserial PRIMARY KEY,
  company    text NOT NULL,
  first_name text NOT NULL,
  last_name  text NOT NULL,
  email      text NOT NULL,
  consumer   boolean NOT NULL,
  provider   boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS signup_company ON signups (company);
CREATE UNIQUE INDEX IF NOT EXISTS signup_email ON signups (lower(email));

-- The operator can stop a machine that misbehaves; the owner sees why.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS blocked text NOT NULL DEFAULT '';

-- What a company admin last allowed a person, applied while their sign-in token
-- may still say more.
CREATE TABLE IF NOT EXISTS member_rights (
  subject text PRIMARY KEY, admin boolean NOT NULL, consumer boolean NOT NULL, provider boolean NOT NULL,
  changed_at timestamptz NOT NULL DEFAULT now()
);

-- Where a machine is and what powers it, as its owner says; its round trip to
-- this server, as it measures itself.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS country text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS green boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS ping_ms integer NOT NULL DEFAULT 0;
-- A job may require a country, and may prefer renewable power.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS country text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS green boolean NOT NULL DEFAULT false;

-- Places a customer wants latency measured to, and what machines measured.
CREATE TABLE IF NOT EXISTS latency_targets (
  id bigserial PRIMARY KEY, account_id bigint, name text NOT NULL, host text NOT NULL,
  kind text NOT NULL DEFAULT 'service'
);
CREATE UNIQUE INDEX IF NOT EXISTS latency_target_name ON latency_targets ((COALESCE(account_id, 0)), name);
CREATE TABLE IF NOT EXISTS latency (
  node_id bigint NOT NULL, target_id bigint NOT NULL REFERENCES latency_targets(id) ON DELETE CASCADE,
  ms integer NOT NULL, -- -1: no answer
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS latency_newest ON latency (node_id, target_id, at DESC);
-- The owner may refuse to measure.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS probes boolean NOT NULL DEFAULT true;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS confidential_hw text NOT NULL DEFAULT '';
-- A job may require a latency at most this, from a target or (0) to this server.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS latency_target bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS max_latency integer NOT NULL DEFAULT 0;

-- Where a machine's country comes from: its cloud provider, or its owner.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS cloud text NOT NULL DEFAULT ''; -- for example aws:eu-west-1
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS verified boolean NOT NULL DEFAULT false; -- checked by the operator

-- What the machine was like when it took the job, so a finished job can still
-- say where it ran after the machine changes or is removed.
ALTER TABLE leases ADD COLUMN IF NOT EXISTS node_info jsonb;
CREATE OR REPLACE FUNCTION note_node() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  SELECT jsonb_build_object(
    -- a company is named only to itself and its partners
    'company', CASE WHEN n.account_id IS NULL THEN 'ComputeMesh'
      WHEN n.account_id IS NOT DISTINCT FROM j.account_id OR EXISTS (SELECT 1 FROM partners p JOIN accounts c
        ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = j.account_id)
      THEN (SELECT name FROM accounts WHERE id = n.account_id) ELSE 'Community' END,
    'country', n.country, 'cloud', n.cloud, 'verified', n.verified, 'green', n.green,
    'level', CASE WHEN to_jsonb(n)->>'batch_only' = 'true' THEN 'Isolated (Firecracker)' WHEN n.isolated THEN 'Isolated (VM)' WHEN n.sandboxed THEN 'Standard (gVisor)' ELSE 'No isolation' END,
    'arch', n.arch, 'ping_ms', n.ping_ms,
    'place', t.name, 'place_ms', t.ms)
  INTO NEW.node_info
  FROM nodes n CROSS JOIN jobs j
  LEFT JOIN LATERAL (SELECT lt.name, l.ms FROM latency_targets lt JOIN latency l ON l.target_id = lt.id
    WHERE lt.account_id IS NOT DISTINCT FROM j.account_id AND l.node_id = NEW.node_id AND l.ms >= 0
    ORDER BY (lt.id = j.latency_target) DESC, l.at DESC LIMIT 1) t ON true
  WHERE n.id = NEW.node_id AND j.id = NEW.job_id;
  RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS note_node ON leases;
CREATE TRIGGER note_node BEFORE INSERT ON leases FOR EACH ROW EXECUTE FUNCTION note_node();
-- People who asked to be emailed, always at the address they sign in with.
CREATE TABLE IF NOT EXISTS email_subs (
  account_id bigint REFERENCES accounts,
  username   text NOT NULL,
  email      text NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS email_sub ON email_subs ((COALESCE(account_id, 0)), username);
-- Messages waiting to be sent.
CREATE TABLE IF NOT EXISTS email_outbox (
  id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  address text NOT NULL,
  subject text NOT NULL,
  body    text NOT NULL,
  tries   integer NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now()
);
-- An always-on agent: when a run ends it is queued again, until cancelled.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS always boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS restarts integer NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS restart_at timestamptz;
CREATE OR REPLACE FUNCTION keep_running() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN
	NEW.state := 'pending';
	NEW.attempts := 0;
	NEW.restarts := OLD.restarts + 1;
	-- A program that keeps crashing is started less often, up to every 5 minutes.
	NEW.restart_at := now() + least(NEW.restarts, 30) * interval '10 seconds';
	RETURN NEW;
END $$;
-- Named to run before the triggers that erase secrets from finished jobs.
DROP TRIGGER IF EXISTS a_keep_running ON jobs;
CREATE TRIGGER a_keep_running BEFORE UPDATE OF state ON jobs FOR EACH ROW
	WHEN (NEW.always AND NEW.state IN ('succeeded','failed')) EXECUTE FUNCTION keep_running();

-- microVM machines run batch jobs only
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS batch_only boolean NOT NULL DEFAULT false;

-- Agreements: a provider publishes terms, a company accepts them, and they are enforced.
ALTER TABLE listings ADD COLUMN IF NOT EXISTS terms jsonb NOT NULL DEFAULT '{}';
ALTER TABLE listings ADD COLUMN IF NOT EXISTS terms_version integer NOT NULL DEFAULT 0;
-- The copy both sides agreed to. Later changes to the listing do not alter it.
ALTER TABLE partners ADD COLUMN IF NOT EXISTS agreement jsonb;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS requested_by text;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS requested_at timestamptz;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS accepted_by text;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS accepted_at timestamptz;
-- Why a partner's job may not start on a machine under an agreement; '' if it may.
CREATE OR REPLACE FUNCTION terms_breach(t jsonb, at timestamptz, seconds integer, price bigint, country text, isolated boolean)
RETURNS text LANGUAGE sql STABLE AS $$
	SELECT CASE
		WHEN t IS NULL THEN ''
		WHEN COALESCE((t->>'vm_only')::boolean, false) AND NOT isolated THEN 'only virtual machine isolation'
		WHEN jsonb_typeof(t->'countries') = 'array' AND t->'countries' <> '[]' AND NOT (t->'countries') ? country THEN 'only machines in the agreed countries'
		WHEN COALESCE((t->>'max_price')::bigint, 0) > 0 AND price > (t->>'max_price')::bigint THEN 'only machines up to the agreed hourly price'
		WHEN COALESCE((t->>'max_minutes')::int, 0) > 0 AND seconds > (t->>'max_minutes')::int * 60 THEN 'only jobs with a shorter time limit'
		WHEN jsonb_typeof(t->'days') = 'array' AND t->'days' <> '[]' AND NOT (t->'days') @> to_jsonb(extract(dow FROM at AT TIME ZONE 'UTC')::int) THEN 'jobs only on the agreed days'
		WHEN COALESCE((t->>'from')::int, 0) <> COALESCE((t->>'to')::int, 0) AND NOT CASE
			WHEN (t->>'from')::int < (t->>'to')::int
				THEN extract(hour FROM at AT TIME ZONE 'UTC') >= (t->>'from')::int AND extract(hour FROM at AT TIME ZONE 'UTC') < (t->>'to')::int
			ELSE extract(hour FROM at AT TIME ZONE 'UTC') >= (t->>'from')::int OR extract(hour FROM at AT TIME ZONE 'UTC') < (t->>'to')::int
		END THEN 'jobs only in the agreed hours'
		ELSE '' END
$$;

-- What a company tells others about itself.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS profile jsonb NOT NULL DEFAULT '{}';

-- Jobs that finished before variables were erased.
UPDATE jobs SET env = ARRAY['erased'] WHERE state IN ('succeeded','failed','cancelled')
	AND cardinality(env) > 0 AND env <> ARRAY['erased'];
-- What a job prints is stored on a signal-only server only when asked for.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS keep_logs boolean NOT NULL DEFAULT false;
