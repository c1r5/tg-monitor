IMAGE ?= ghcr.io/c1r5/tg-monitor:latest

.PHONY: deploy
deploy:
	IMAGE=$(IMAGE) docker compose pull
	IMAGE=$(IMAGE) docker compose up -d --no-build --remove-orphans
