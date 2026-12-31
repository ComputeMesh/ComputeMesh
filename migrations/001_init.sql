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
ALTER TABLE access_keys ADD COLUMN IF NOT EXISTS expires_at timestamptz; -- NULL: until revoked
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
CREATE INDEX IF NOT EXISTS jobs_batch ON jobs (batch_id) WHERE batch_id IS NOT NULL;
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
    'level', CASE WHEN to_jsonb(n)->>'confidential' = 'true' THEN 'Confidential (AMD SEV-SNP)' WHEN n.isolated AND to_jsonb(n)->>'batch_only' = 'true' THEN 'Isolated (Firecracker)' WHEN n.isolated THEN 'Isolated (VM)' WHEN n.sandboxed THEN 'Standard (gVisor)' ELSE 'No isolation' END,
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
-- Imported clusters, which have this name, run batch jobs only. Newer agents say so.
UPDATE nodes SET batch_only = true WHERE owner = 'kubernetes-cluster' AND NOT batch_only;

-- Agreements: a provider publishes terms, a company accepts them, and they are enforced.
ALTER TABLE listings ADD COLUMN IF NOT EXISTS terms jsonb NOT NULL DEFAULT '{}';
ALTER TABLE listings ADD COLUMN IF NOT EXISTS terms_version integer NOT NULL DEFAULT 0;
-- The copy both sides agreed to. Later changes to the listing do not alter it.
ALTER TABLE partners ADD COLUMN IF NOT EXISTS agreement jsonb;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS requested_by text;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS requested_at timestamptz;
-- A provider can show itself to chosen companies only: their short names, in small letters.
ALTER TABLE listings ADD COLUMN IF NOT EXISTS restricted boolean NOT NULL DEFAULT false;
ALTER TABLE listings ADD COLUMN IF NOT EXISTS allowed text[] NOT NULL DEFAULT '{}';
-- The names in allowed are invitations. A company is told of one only once by the
-- same provider, also if it is invited again, so nobody can send it spam.
CREATE TABLE IF NOT EXISTS invites (
  owner   bigint NOT NULL REFERENCES accounts,
  invited bigint NOT NULL REFERENCES accounts,
  told_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (owner, invited)
);
-- Invitations to companies that are not here yet. Only the hash of the secret in
-- the link is kept. A row is deleted once it is used, declined or over.
CREATE TABLE IF NOT EXISTS company_invites (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  owner      bigint NOT NULL REFERENCES accounts,
  company    text NOT NULL,
  first_name text NOT NULL,
  last_name  text NOT NULL,
  email      text NOT NULL,
  invited_by text NOT NULL,
  token      text NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS company_invites_email ON company_invites (owner, lower(email));
ALTER TABLE signups ADD COLUMN IF NOT EXISTS invite bigint REFERENCES company_invites ON DELETE SET NULL;
-- Whether a provider hides from an account. Companies it already deals with still see it.
CREATE OR REPLACE FUNCTION hidden_from(owner bigint, viewer bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM listings v WHERE v.account_id = $1 AND v.restricted AND NOT EXISTS (
    SELECT 1 FROM accounts c WHERE c.id = $2 AND c.external_id LIKE 'company:%'
      AND (lower(substr(c.external_id, 9)) = ANY(v.allowed)
        OR EXISTS (SELECT 1 FROM partners p WHERE p.owner = $1 AND p.company = substr(c.external_id, 9)))))
$$;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS accepted_by text;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS accepted_at timestamptz;
CREATE OR REPLACE FUNCTION euros(v bigint) RETURNS text LANGUAGE sql IMMUTABLE AS $$
	SELECT '€' || to_char(v / 1000000.0, 'FM999999990.0099')
$$;
-- Every reason why a partner's job may not start on a machine under an agreement; '' if it may.
CREATE OR REPLACE FUNCTION terms_breach(t jsonb, at timestamptz, seconds integer, price bigint, country text, isolated boolean)
RETURNS text LANGUAGE sql STABLE AS $$
	SELECT concat_ws('; ',
		CASE WHEN COALESCE((t->>'vm_only')::boolean, false) AND NOT isolated THEN 'only machines with virtual machine isolation, and this one has none' END,
		CASE WHEN jsonb_typeof(t->'countries') = 'array' AND t->'countries' <> '[]' AND NOT (t->'countries') ? country
			THEN 'only machines in ' || (SELECT string_agg(c, ', ') FROM jsonb_array_elements_text(t->'countries') c) || ', and this one ' || CASE WHEN country = '' THEN 'states no country' ELSE 'is in ' || country END END,
		CASE WHEN COALESCE((t->>'max_price')::bigint, 0) > 0 AND price > (t->>'max_price')::bigint THEN 'only machines up to ' || euros((t->>'max_price')::bigint) || ' per hour' END,
		CASE WHEN COALESCE((t->>'max_minutes')::int, 0) > 0 AND seconds > (t->>'max_minutes')::int * 60 THEN 'only jobs with a time limit of up to ' || (t->>'max_minutes') || ' min' END,
		CASE WHEN jsonb_typeof(t->'days') = 'array' AND t->'days' <> '[]' AND NOT (t->'days') @> to_jsonb(extract(dow FROM at AT TIME ZONE 'UTC')::int)
			THEN 'jobs start only on ' || (SELECT string_agg((ARRAY['Sunday','Monday','Tuesday','Wednesday','Thursday','Friday','Saturday'])[d::int + 1], ', ') FROM jsonb_array_elements_text(t->'days') d) || ' (UTC)' END,
		CASE WHEN COALESCE((t->>'from')::int, 0) <> COALESCE((t->>'to')::int, 0) AND NOT CASE
			WHEN (t->>'from')::int < (t->>'to')::int
				THEN extract(hour FROM at AT TIME ZONE 'UTC') >= (t->>'from')::int AND extract(hour FROM at AT TIME ZONE 'UTC') < (t->>'to')::int
			ELSE extract(hour FROM at AT TIME ZONE 'UTC') >= (t->>'from')::int OR extract(hour FROM at AT TIME ZONE 'UTC') < (t->>'to')::int
		END THEN 'jobs start only from ' || (t->>'from') || ':00 to ' || (t->>'to') || ':00 UTC' END)
$$;

-- What a company tells others about itself.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS profile jsonb NOT NULL DEFAULT '{}';

-- Jobs that finished before variables were erased.
UPDATE jobs SET env = ARRAY['erased'] WHERE state IN ('succeeded','failed','cancelled')
	AND cardinality(env) > 0 AND env <> ARRAY['erased'];
-- What a job prints is stored on a signal-only server only when asked for.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS keep_logs boolean NOT NULL DEFAULT false;
-- Interruptible jobs cost less and give way when the machine's owner reclaims it.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS interruptible boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS spot_price bigint NOT NULL DEFAULT 0; -- 0: same as price
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reclaim_at timestamptz; -- NULL: not reclaimed
-- What cards a machine has, so jobs can require enough GPU memory.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS gpu_model text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS gpu_mem_mb int NOT NULL DEFAULT 0;
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS gpu_mem_mb int NOT NULL DEFAULT 0;
-- A named volume follows a job from machine to machine through the customer's storage.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS volume text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS volumes boolean NOT NULL DEFAULT false; -- its agent can mount one
-- A pod is a job its owner reaches with SSH, using this public key.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS ssh_key text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS pods boolean NOT NULL DEFAULT false;         -- its agent can serve one
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS partner_pods boolean NOT NULL DEFAULT false; -- the owner lets partners
-- Where the owner says a pod is reached; no host means no SSH here.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS ssh_host text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS ssh_port int NOT NULL DEFAULT 0;
-- Set while a pod listens, so its owner knows where to connect and what to trust.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS ssh_host text NOT NULL DEFAULT '';
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS ssh_port int NOT NULL DEFAULT 0;
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS ssh_fingerprint text NOT NULL DEFAULT '';

-- What a customer must be told. Triggers write them, so no way of changing a
-- price or taking a machine away can forget to.
CREATE TABLE IF NOT EXISTS notices (
  id         bigserial PRIMARY KEY,
  account_id bigint NOT NULL REFERENCES accounts,
  node_id    bigint NOT NULL,
  kind       text NOT NULL, -- price, stopped or ending
  text       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  read_at    timestamptz
);
CREATE INDEX IF NOT EXISTS notices_by_account ON notices (account_id, id DESC);
-- The price a customer keeps paying after the owner raised it, until accepted.
CREATE TABLE IF NOT EXISTS agreed_prices (
  account_id bigint NOT NULL REFERENCES accounts,
  node_id    bigint NOT NULL REFERENCES nodes,
  price      bigint NOT NULL,
  spot       bigint NOT NULL, -- for interruptible jobs
  PRIMARY KEY (account_id, node_id)
);
-- What a machine costs one customer per hour: never more than they agreed to.
CREATE OR REPLACE FUNCTION price_for(node bigint, buyer bigint, interruptible boolean)
RETURNS bigint LANGUAGE sql STABLE AS $$
	SELECT LEAST(CASE WHEN interruptible AND n.spot_price > 0 THEN n.spot_price ELSE n.price END,
		(SELECT CASE WHEN interruptible THEN a.spot ELSE a.price END FROM agreed_prices a WHERE a.node_id = n.id AND a.account_id = buyer))
	FROM nodes n WHERE n.id = node
$$;
CREATE OR REPLACE FUNCTION price_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  buyer bigint; kept agreed_prices; had bigint; had_spot bigint; said text;
  spot bigint := COALESCE(NULLIF(NEW.spot_price, 0), NEW.price);
BEGIN
  IF OLD.price = 0 THEN RETURN NEW; END IF; -- a first price changes nothing for anyone
  FOR buyer IN SELECT c.id FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
    WHERE p.accepted AND p.owner = NEW.account_id LOOP
    SELECT * INTO kept FROM agreed_prices a WHERE a.account_id = buyer AND a.node_id = NEW.id;
    had := COALESCE(kept.price, OLD.price);
    had_spot := COALESCE(kept.spot, NULLIF(OLD.spot_price, 0), OLD.price);
    -- Only the latest word on a machine's price is worth reading.
    DELETE FROM notices WHERE account_id = buyer AND node_id = NEW.id AND kind = 'price' AND read_at IS NULL;
    IF NEW.price > had OR spot > had_spot THEN
      INSERT INTO agreed_prices VALUES (buyer, NEW.id, had, had_spot) ON CONFLICT DO NOTHING;
      said := format('Machine #%s: the owner raised the price from %s to %s per hour (Spot %s to %s). You keep paying the old price until you accept.',
        NEW.id, euros(had), euros(NEW.price), euros(had_spot), euros(spot));
    ELSE
      DELETE FROM agreed_prices WHERE account_id = buyer AND node_id = NEW.id;
      said := format('Machine #%s now costs %s per hour (Spot %s).', NEW.id, euros(NEW.price), euros(spot));
    END IF;
    INSERT INTO notices (account_id, node_id, kind, text) VALUES (buyer, NEW.id, 'price', said);
  END LOOP;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER price_changed AFTER UPDATE OF price, spot_price ON nodes FOR EACH ROW
  WHEN (OLD.price <> NEW.price OR OLD.spot_price <> NEW.spot_price) EXECUTE FUNCTION price_changed();
-- A job lost the machine it was running on.
CREATE OR REPLACE FUNCTION job_stopped() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO notices (account_id, node_id, kind, text)
  SELECT j.account_id, NEW.node_id, 'stopped', format('Job #%s stopped: machine #%s %s. Open the job to see whether it is waiting for another machine or has failed.',
    j.id, NEW.node_id, CASE NEW.outcome WHEN 'lost' THEN 'went offline' WHEN 'reclaimed' THEN 'was taken back by its owner' WHEN 'booked' THEN 'was booked by another company' WHEN 'maintenance' THEN 'went into maintenance' ELSE 'was taken out of service' END)
  FROM jobs j WHERE j.id = NEW.job_id AND j.account_id IS NOT NULL;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER job_stopped AFTER UPDATE OF active ON leases FOR EACH ROW
  WHEN (OLD.active AND NOT NEW.active AND NEW.outcome IN ('lost', 'released', 'reclaimed', 'booked', 'maintenance')) EXECUTE FUNCTION job_stopped();
-- A machine being removed leaves at this time; NULL: it stays.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS remove_at timestamptz;
-- The owner asked for the machine back, or removes it: say so while the job still
-- runs. Taking it back stops other companies' Spot jobs; removing it stops them all.
CREATE OR REPLACE FUNCTION machine_ending() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE removing boolean := OLD.remove_at IS NULL AND NEW.remove_at IS NOT NULL;
BEGIN
  INSERT INTO notices (account_id, node_id, kind, text)
  SELECT j.account_id, NEW.id, 'ending', format('Machine #%s is being %s by its owner. Job #%s stops at %s UTC and moves to another machine.',
    NEW.id, CASE WHEN removing THEN 'removed' ELSE 'taken back' END, j.id,
    to_char(CASE WHEN removing THEN NEW.remove_at ELSE NEW.reclaim_at END AT TIME ZONE 'UTC', 'HH24:MI:SS'))
  FROM leases l JOIN jobs j ON j.id = l.job_id
  WHERE l.node_id = NEW.id AND l.active AND (removing OR j.interruptible) AND j.account_id IS NOT NULL
    AND j.account_id IS DISTINCT FROM NEW.account_id;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER machine_ending AFTER UPDATE OF reclaim_at, remove_at ON nodes FOR EACH ROW
  WHEN ((OLD.reclaim_at IS NULL AND NEW.reclaim_at IS NOT NULL) OR (OLD.remove_at IS NULL AND NEW.remove_at IS NOT NULL)) EXECUTE FUNCTION machine_ending();

-- An old job whose details were deleted. Its size, machine and charges stay, as billing records.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS forgotten boolean NOT NULL DEFAULT false;

-- Confidential jobs: sealed by the customer, opened only inside an encrypted
-- virtual machine. This server passes on the machine's evidence and the wrapped
-- key; it can read neither the job nor the key.
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS confidential boolean NOT NULL DEFAULT false;
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS confidential boolean NOT NULL DEFAULT false;
ALTER TABLE leases ADD COLUMN IF NOT EXISTS evidence bytea;
ALTER TABLE leases ADD COLUMN IF NOT EXISTS wrapped_key bytea;

-- A web app in a pod, by the port it listens on. Browsers reach it directly at
-- the machine's SSH address, under a name and certificate of its own.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS web_port int NOT NULL DEFAULT 0;
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS web_ready boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS web boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS web_cert text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS web_key text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS web_cert_at timestamptz;

-- The highest price a job's owner chose, kept for running it again; 0 is none.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS max_price bigint NOT NULL DEFAULT 0;

-- The owner lends the machine for Spot jobs only, so it can always be taken back.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS spot_only boolean NOT NULL DEFAULT false;
-- How the internet sees a machine. Only its owner is shown this.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS public_ip text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS public_direct boolean NOT NULL DEFAULT false; -- the address is the machine's own
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS host_ssh boolean NOT NULL DEFAULT false;      -- an SSH server runs on it
-- The last check of whether a port on it can be reached, asked for by its owner.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_ask int NOT NULL DEFAULT 0; -- the port to check; 0: nothing asked
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_asked timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_port int NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_result text NOT NULL DEFAULT ''; -- open, closed, busy or private
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_ssh boolean NOT NULL DEFAULT false; -- port 22 answers from outside
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_at timestamptz;
-- Well-known services on it that answered from outside in that check.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_open int[] NOT NULL DEFAULT '{}';
-- What else that check found: programs that listen, whether a firewall is there, and outgoing connections.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS reach_report jsonb;
-- How many more machines a token can add.
ALTER TABLE enroll_tokens ADD COLUMN IF NOT EXISTS uses int NOT NULL DEFAULT 1;

-- Who may connect to a job over SSH or the web: addresses and ranges. Empty is anyone.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS allow_ips text[] NOT NULL DEFAULT '{}';
-- The machine's agent enforces that list, and its owner may ask every job for one.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS firewall boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS require_allow boolean NOT NULL DEFAULT false;
-- A job's model file stays on the machine for the next run. Otherwise it is deleted with the job.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS keep_model boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS leases_by_node ON leases (node_id);

-- The consumer ends a running pod and keeps its files. The machine hears it with its next renewal.
ALTER TABLE jobs  ADD COLUMN IF NOT EXISTS finish boolean NOT NULL DEFAULT false;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS finishes boolean NOT NULL DEFAULT false; -- its agent can do that

-- People's public SSH keys, to choose from when deploying a pod. A job keeps its own copy.
CREATE TABLE IF NOT EXISTS ssh_keys (
  id          bigserial PRIMARY KEY,
  account_id  bigint REFERENCES accounts,
  owner       text NOT NULL, -- the person's username
  name        text NOT NULL,
  key         text NOT NULL,
  fingerprint text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS ssh_key_once ON ssh_keys ((COALESCE(account_id, 0)), owner, fingerprint);

-- Bookings: one company keeps another's machine for itself for some days, at a
-- price the consumer offered once and the provider accepted, mostly automatically.
CREATE TABLE IF NOT EXISTS bookings (
  id           bigserial PRIMARY KEY,
  node_id      bigint NOT NULL REFERENCES nodes,
  provider     bigint NOT NULL REFERENCES accounts,
  consumer     bigint NOT NULL REFERENCES accounts,
  state        text NOT NULL DEFAULT 'open'
               CHECK (state IN ('open','declined','withdrawn','expired','taken','booked','cancelled','ended')),
  turn         text NOT NULL,       -- who answers: provider or consumer
  answer_by    timestamptz NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  -- what was agreed; the days and price never change afterwards
  days         int    NOT NULL DEFAULT 0,
  price        bigint NOT NULL DEFAULT 0,
  agreed_at    timestamptz,
  agreed_by    text NOT NULL DEFAULT '',
  starts_at    timestamptz,
  ends_at      timestamptz,         -- earlier than planned once somebody ends it
  started      boolean NOT NULL DEFAULT false,
  ended_by     text NOT NULL DEFAULT '', -- consumer, provider, offline or unpaid
  broken       boolean NOT NULL DEFAULT false, -- the provider ended it without the notice
  -- The consumer pays each part in advance. The provider gets it when the part
  -- is over, less the time the machine could not be used.
  paid_days    int    NOT NULL DEFAULT 0,
  settled_days int    NOT NULL DEFAULT 0,
  down_since   timestamptz,         -- NULL: the machine can be used
  down_s       double precision NOT NULL DEFAULT 0, -- in the part being settled
  warned_days  int    NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS bookings_by_node ON bookings (node_id) WHERE state = 'booked';
CREATE TABLE IF NOT EXISTS booking_offers (
  id         bigserial PRIMARY KEY,
  booking_id bigint NOT NULL REFERENCES bookings ON DELETE CASCADE,
  side       text NOT NULL,         -- provider or consumer
  actor      text NOT NULL,
  price      bigint NOT NULL,       -- for the whole time
  days       int NOT NULL,
  starts_at  timestamptz,           -- NULL: as soon as it is accepted
  message    text NOT NULL DEFAULT '',
  refused    boolean NOT NULL DEFAULT false, -- below the provider's lowest price
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS booking_offers_by_booking ON booking_offers (booking_id, id);
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS bookable boolean NOT NULL DEFAULT true;
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_day bigint NOT NULL DEFAULT 0; -- a day at this price is booked at once; 0: never
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_min bigint NOT NULL DEFAULT 0; -- a day for less is refused; only the owner sees it
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_auto boolean NOT NULL DEFAULT false; -- answer offers at once, by the lowest price
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_prices jsonb NOT NULL DEFAULT '[]'; -- steps: days, start and least, a day each
-- The two prices above became a list. A machine that booked at one price goes on
-- to accept that price only, never less: its owner has not agreed to more.
UPDATE nodes SET book_auto = book_day > 0, book_prices = jsonb_build_array(jsonb_build_object('days', 1, 'start', book_day, 'least', CASE WHEN book_day > 0 THEN book_day ELSE book_min END)),
	book_day = 0, book_min = 0 WHERE book_day > 0 OR book_min > 0;
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_many int NOT NULL DEFAULT 0; -- whoever books so many together
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS book_off  int NOT NULL DEFAULT 0; -- pays so many percent less
-- Machines booked together share the id of the first booking. Each is paid for,
-- fails and ends on its own.
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS group_id bigint;
CREATE INDEX IF NOT EXISTS bookings_by_group ON bookings (group_id) WHERE group_id IS NOT NULL;
-- Machines of one owner with the same name here stand in one private network. A
-- check tells them a secret word and each other's addresses, for two minutes.
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS pool           text NOT NULL DEFAULT '';
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS link_asked     timestamptz;
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS link_word      text NOT NULL DEFAULT '';
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS link_addresses text[];
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS links          jsonb; -- id, ok, ms and mbps for each other machine
-- What partners see instead of the group's name. It says nothing about the machines.
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS link_group     int NOT NULL DEFAULT 0;
UPDATE nodes n SET link_group=g.number FROM (SELECT account_id, pool, 10000 + floor(random()*90000)::int AS number FROM nodes
	WHERE pool<>'' AND link_asked IS NOT NULL GROUP BY account_id, pool HAVING max(link_group)=0) g
	WHERE n.pool=g.pool AND n.account_id IS NOT DISTINCT FROM g.account_id;
-- One job on several machines together: one row of jobs for each, in one batch.
ALTER TABLE nodes  ADD COLUMN IF NOT EXISTS wires          boolean NOT NULL DEFAULT false; -- its agent can connect them
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS team_size      int NOT NULL DEFAULT 0;
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS team_node      int NOT NULL DEFAULT 0;
ALTER TABLE leases ADD COLUMN IF NOT EXISTS mesh_cert      text NOT NULL DEFAULT ''; -- a fingerprint, while the job runs
ALTER TABLE leases ADD COLUMN IF NOT EXISTS mesh_addresses text[];
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS spread boolean NOT NULL DEFAULT false; -- on any machine booked together with its own
ALTER TABLE jobs   ADD COLUMN IF NOT EXISTS booking_id bigint REFERENCES bookings; -- runs only on that booking's machine
CREATE INDEX IF NOT EXISTS jobs_by_booking ON jobs (booking_id) WHERE booking_id IS NOT NULL;
ALTER TABLE ledger ADD COLUMN IF NOT EXISTS booking_id bigint REFERENCES bookings;
-- Notices about bookings are emailed as well.
ALTER TABLE notices ADD COLUMN IF NOT EXISTS title text NOT NULL DEFAULT '';
ALTER TABLE notices ADD COLUMN IF NOT EXISTS mailed boolean NOT NULL DEFAULT true;
-- What the first so many days of a booking cost. Parts always add up to the price.
CREATE OR REPLACE FUNCTION booking_cost(price bigint, days int, first int) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$
	SELECT price * LEAST(first, days) / days
$$;
-- The next part a booking has to pay: a week, or what is left of it.
CREATE OR REPLACE FUNCTION booking_next(b bookings) RETURNS bigint LANGUAGE sql STABLE AS $$
	SELECT CASE WHEN b.state <> 'booked' OR b.starts_at + b.paid_days * interval '24 hours' >= b.ends_at THEN 0
		-- not beyond the day it ends, if somebody ended it early
		ELSE booking_cost(b.price, b.days, LEAST(b.paid_days + 7, ceil(extract(epoch FROM b.ends_at - b.starts_at) / 86400)::int)) - booking_cost(b.price, b.days, b.paid_days) END
$$;

-- A company's logo, always a PNG this server drew. logo_new waits for the operator.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS logo bytea;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS logo_new bytea;

-- What a machine's agent measured on it: disk, download and a test job. The
-- agent runs on the provider's machine, so this helps to find faults; it proves nothing.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS checked jsonb;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS checked_at timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS check_asked boolean NOT NULL DEFAULT false; -- the owner wants a new one

-- Maintenance the owner announced. Jobs stop when it starts, and none run until it ends.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS maint_from timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS maint_to timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS maint_note text NOT NULL DEFAULT '';

-- Tell the company when its credit falls below this; 0: never.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS low_credit bigint NOT NULL DEFAULT 5000000;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS told_low boolean NOT NULL DEFAULT false;

-- A data centre certificate, as the company describes it. certificate_new waits
-- for the operator, who checks it with whoever issued it.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS certificate jsonb;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS certificate_new jsonb;

-- "Tell me when it's free": each is used up by one notice.
CREATE TABLE IF NOT EXISTS watches (
  id         bigserial PRIMARY KEY,
  account_id bigint NOT NULL REFERENCES accounts,
  gpu_model  text   NOT NULL DEFAULT '', -- part of the name; '' is any
  gpu_mem_mb int    NOT NULL DEFAULT 0,  -- of one card
  gpus       int    NOT NULL DEFAULT 0,
  cpu        int    NOT NULL DEFAULT 0,
  mem_mb     int    NOT NULL DEFAULT 0,
  max_price  bigint NOT NULL DEFAULT 0,  -- per hour; 0 is any
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS watches_by_account ON watches (account_id);

-- For the public status page: the minutes of each day this server was working,
-- and what the operator wrote about problems.
CREATE TABLE IF NOT EXISTS uptime (
  day     date PRIMARY KEY, -- UTC
  minutes int  NOT NULL DEFAULT 0,
  last_at timestamptz NOT NULL,
  since   timestamptz NOT NULL -- the first minute counted that day
);
CREATE TABLE IF NOT EXISTS incidents (
  id          bigserial PRIMARY KEY,
  title       text NOT NULL,
  text        text NOT NULL,
  started_at  timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz
);

-- A change of a company's profile that the other side, company or operator, has
-- not accepted yet.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS profile_new jsonb;

-- A free test of a machine: its owner allows them, and the job that is one names
-- the machine, also after that is gone.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS trials boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS trial_node bigint;
CREATE INDEX IF NOT EXISTS jobs_trials ON jobs (account_id, trial_node) WHERE trial_node IS NOT NULL;

-- A provider can pause a partner: the partnership and its terms stay, but no new
-- job of that company starts on the provider's machines. Bookings go on.
ALTER TABLE partners ADD COLUMN IF NOT EXISTS paused boolean NOT NULL DEFAULT false;
CREATE OR REPLACE FUNCTION paused_for(owner bigint, viewer bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
    WHERE p.owner = $1 AND p.paused AND c.id = $2)
$$;
-- The provider stops this one run then, because it pauses or leaves the company.
ALTER TABLE leases ADD COLUMN IF NOT EXISTS stop_at timestamptz;

-- A new machine waits for its company's OK. Until then it is blocked, and its
-- screen and the web app show the same code. '' is approved.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS join_code text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS join_from text NOT NULL DEFAULT '';

-- What a provider says about the machines of one command. The group is joined
-- only with the approval: its machines tell each other their private addresses.
ALTER TABLE enroll_tokens ADD COLUMN IF NOT EXISTS pool text NOT NULL DEFAULT '';
ALTER TABLE enroll_tokens ADD COLUMN IF NOT EXISTS node_type text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS join_pool text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS node_type text NOT NULL DEFAULT '';

-- Machines ask for work all the time: finished jobs must not slow that down.
CREATE INDEX IF NOT EXISTS jobs_unfinished ON jobs (created_at) WHERE state IN ('pending','assigned','running');
CREATE INDEX IF NOT EXISTS jobs_by_account ON jobs (account_id, id DESC);
CREATE INDEX IF NOT EXISTS leases_by_job ON leases (job_id);
CREATE INDEX IF NOT EXISTS nodes_by_account ON nodes (account_id);

-- What the operator chose for billing. No row: the server's defaults.
CREATE TABLE IF NOT EXISTS billing_rules (
  one         boolean PRIMARY KEY DEFAULT true CHECK (one),
  fee_percent int NOT NULL,
  unit        int NOT NULL CHECK (unit > 0), -- seconds; a started one counts in full
  least       int NOT NULL                   -- the shortest time charged, in seconds
);
-- A job and a booking keep the rules they were agreed with. The defaults are
-- those from before the operator could choose.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS fee_percent int NOT NULL DEFAULT 15;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS bill_unit int NOT NULL DEFAULT 1;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS bill_least int NOT NULL DEFAULT 60;
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS fee_percent int NOT NULL DEFAULT 15;
CREATE OR REPLACE FUNCTION billed_seconds(used double precision, unit int, shortest int) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$
  SELECT (ceil(GREATEST($1, $3) / $2) * $2)::bigint
$$;

-- The kinds of email a person switched on, and those for company admins they
-- switched off. Rows from before are those of the one choice there was.
ALTER TABLE email_subs ADD COLUMN IF NOT EXISTS kinds text[] NOT NULL DEFAULT '{job_done,job_failed,offline,online}';
ALTER TABLE email_subs ADD COLUMN IF NOT EXISTS muted text[] NOT NULL DEFAULT '{}';

-- How long each machine was online, by day (UTC), and how busy it was in the last
-- 24 hours. nodes.up is the summary that is shown, made every 10 minutes.
CREATE TABLE IF NOT EXISTS node_days (
  node_id bigint NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  day     date NOT NULL,
  minutes int NOT NULL DEFAULT 0,
  excused int NOT NULL DEFAULT 0, -- offline in announced maintenance
  last_at timestamptz,
  PRIMARY KEY (node_id, day)
);
CREATE TABLE IF NOT EXISTS node_load (
  node_id bigint NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  at      timestamptz NOT NULL,
  cpu real, mem real, disk real, io real, gpu real, gpu_mem real,
  PRIMARY KEY (node_id, at)
);
CREATE INDEX IF NOT EXISTS node_load_at ON node_load (at);
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS up_since timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS up_at timestamptz;
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS up jsonb;
