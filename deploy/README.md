# deploy

Infrastructure as code and the local Docker Compose stack. Anything that touches real infrastructure is run by a human only. Secrets: SOPS + age, `deploy/secrets/*.enc.yaml`; the age key never enters the repo or agent sessions.
