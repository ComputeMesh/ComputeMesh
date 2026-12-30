#!/bin/sh
# Starts a private GitLab on the test machine and makes a token for it. It needs
# about 5 GB of memory and a few minutes. Run setup.sh first, then:
#   sh test/gpu/gitlab.sh && python3 test/gpu/run.py gitlab
set -eu
W="$HOME/gpu-test"
host=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')
url="http://$host:8929"
docker inspect gpu-test-gitlab >/dev/null 2>&1 || docker run -d --name gpu-test-gitlab --shm-size 256m -p "$host:8929:8929" \
  -e GITLAB_OMNIBUS_CONFIG="external_url '$url'; puma['worker_processes'] = 0; sidekiq['concurrency'] = 5; prometheus_monitoring['enable'] = false; registry['enable'] = false; gitlab_kas['enable'] = false" \
  gitlab/gitlab-ce:latest
until curl -fs -o /dev/null "$url/users/sign_in"; do sleep 5; done
token="glpat-$(openssl rand -hex 10)"
printf '%s' "
u = User.find_by_username('root')
t = u.personal_access_tokens.create!(scopes: ['api', 'create_runner'], name: 'test', expires_at: 2.days.from_now)
t.set_token('$token'); t.save!
puts 'token made'" | docker exec -i gpu-test-gitlab gitlab-rails runner -
(umask 077; printf '{"url": "%s", "token": "%s"}' "$url" "$token" >"$W/gitlab.json")
echo "Ready. Now: python3 test/gpu/run.py gitlab"
