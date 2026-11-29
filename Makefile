IMAGE ?= ghcr.io/c1r5/tg-monitor:latest

.PHONY: deploy
deploy:
	docker compose pull postgres nats
	docker pull $(IMAGE) || { \
		printf '%s\n' "falha ao baixar $(IMAGE)" >&2; \
		exit 1; \
	}
	IMAGE=$(IMAGE) docker compose up -d --no-build --pull never --remove-orphans
