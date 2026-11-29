IMAGE ?= ghcr.io/c1r5/tg-monitor:latest

.PHONY: deploy
deploy:
	gh auth token | docker login ghcr.io -u "$$(gh api user --jq .login)" --password-stdin
	docker compose pull postgres nats
	docker pull $(IMAGE) || { \
		printf '%s\n' "falha ao baixar $(IMAGE). O gh precisa do escopo read:packages: gh auth refresh -s read:packages" >&2; \
		exit 1; \
	}
	IMAGE=$(IMAGE) docker compose up -d --no-build --pull never --remove-orphans
