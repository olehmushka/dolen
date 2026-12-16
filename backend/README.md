# backend

Go module. Bounded-context layout (Three Dots Labs style), wired with uber.fx:

```
cmd/server/main.go     fx.New(...) wiring only
internal/<context>/
  domain/              entities, value objects, rules; no outer imports
  app/                 use cases; declares the interfaces it needs
  ports/               inbound: http, grpc, mqtt subscribers
  adapters/            outbound: postgres, mqtt publisher, clients
  module.go            fx.Module for the context
internal/platform/     config, logging, db, fx base
test/                  integration tests
```

First contexts: devices, telemetry, alerting.
