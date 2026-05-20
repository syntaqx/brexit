// Package temporal is an intentional placeholder for a future
// Temporal-backed implementation of workflows.Engine.
//
// Why it does not exist today:
//
//   - The Postgres + River adapter
//     (internal/adapters/workflows/postgres) covers every workflow
//     Brexit currently ships, with the existing brexit-pg cluster as
//     the only operational dependency.
//   - Temporal Cloud has a real monthly floor (~$100/mo at the time
//     of this writing) that is not worth paying for a prototype.
//   - Self-hosting Temporal adds a non-trivial second stateful
//     system to operate (server, history shards, matching service,
//     elasticsearch for visibility).
//   - Per Brexit's capability-port pattern, a Temporal adapter can
//     be added per-workflow or per-customer later via
//     customer_adapter_config without touching any domain code.
//
// What would justify implementing this:
//
//   - A specific workflow whose authoring cost in raw state-machine
//     code (typically: ≥ ~10 branching states, multi-day saga with
//     compensation logic, deep audit-trail requirements such as AML
//     investigations) materially exceeds the cost of writing it as
//     Temporal workflow code.
//   - A specific enterprise customer demanding the Temporal UI for
//     workflow visibility or replay debugging.
//   - Scale beyond what River-on-Postgres comfortably serves
//     (River is good for low-millions of jobs/day per Postgres
//     primary; beyond that, sharding or a dedicated workflow engine
//     starts to pay).
//
// Implementation sketch when the day comes:
//
//   - Add `BREXIT_WORKFLOWS=temporal` and TEMPORAL_ADDRESS /
//     TEMPORAL_NAMESPACE / TEMPORAL_API_KEY env vars.
//   - Implement workflows.Engine here as a thin wrapper around
//     go.temporal.io/sdk/client.Client. Enqueue → StartWorkflow with
//     a wrapper workflow that just runs an activity. Cancel →
//     CancelWorkflow. Periodic → ScheduleClient.Create.
//   - Register the adapter in the workflows registry next to
//     `postgres`.
//   - Re-add a `cmd/temporal-worker` binary (deleted on 2026-05-19;
//     was a 40-line boot-and-idle stub with no workflows wired).
//     Mirror cmd/worker's structure: load config, dial Temporal,
//     register workflows + activities, supervise on SIGTERM.
//   - Restore the Fly app: add `brexit-temporal-worker` to
//     Makefile FLY_APPS, add a `fly-deploy-temporal-worker` target,
//     and re-add the matrix entry in .github/workflows/deploy.yml.
//     Restore the build step in Dockerfile.
package temporal
