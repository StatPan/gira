# Command Capabilities

This page is generated from Gira's command metadata registry. Update `internal/gira/command_registry.go` first, then refresh this page.

The report covers the public command surface shown by `gira --help`. Compatibility shortcuts and internal diagnostic helpers can accept additional flags; run `gira <command> --help` for the installed binary.

Schema version: `gira-command-capabilities/v1`

| Command | Tier | Workflow role | Aliases | Capability | JSON support | Mutation boundary | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| `gira adopt issues` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | maps selected issues to milestones and labels; --dry-run previews mappings | README.md, docs/adoption-migration-playbook.md, docs-site/quickstart.md |
| `gira adopt repo` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes the adopted repo contract and may normalize issue metadata; --dry-run previews every change | README.md, docs/adoption-migration-playbook.md, docs-site/quickstart.md |
| `gira audit drift` | `supporting` | `none` | none | `read` | `stable_json` | none | docs/external-drift-policy.md, docs-site/readiness-audit.md |
| `gira audit readiness` | `supporting` | `none` | none | `read` | `stable_json` | none | docs-site/readiness-audit.md, docs/dogfood.md |
| `gira audit verify` | `supporting` | `none` | none | `read` | `stable_json` | none | docs-site/readiness-audit.md, docs/dogfood.md |
| `gira audit workflow` | `supporting` | `none` | none | `read` | `stable_json` | none | docs-site/readiness-audit.md, docs/dogfood.md |
| `gira cache prune` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | deletes stale wrapper-managed cache directories only; --dry-run lists them | README.md, docs-site/install.md |
| `gira completion` | `supporting` | `none` | none | `read` | `none` | none | README.md, docs-site/command-reference.md |
| `gira config storage` | `assist` | `none` | none | `read` | `stable_json` | none | docs/global-config-registry.md, docs/state-model.md, docs-site/global-config.md, docs-site/command-reference.md |
| `gira dev pr open` | `compatibility` | `none` | none | `apply_mutation` | `stable_json` | creates a linked PR for the issue branch; this compatibility helper has no dry-run mode | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira dev pr status` | `compatibility` | `none` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira dev start` | `compatibility` | `none` | none | `apply_mutation` | `stable_json` | creates or binds an issue branch; --dry-run previews | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira dispatch goal` | `advanced_orchestration` | `canonical_goal_agent_entry_point` | none | `read` | `stable_json` | none | docs/dispatch-operating-model.md, docs/dispatch-reflection.md, docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira doctor` | `supporting` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/troubleshooting.md |
| `gira epic finish` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | closes the epic and normalizes status labels after child readiness passes; --dry-run previews | docs-site/ticket-workflow.md, docs-site/command-reference.md |
| `gira epic list` | `supporting` | `none` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs-site/command-reference.md |
| `gira epic status` | `supporting` | `none` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs-site/command-reference.md |
| `gira feature check` | `managed_delivery` | `none` | gira feat check | `read` | `stable_json` | none | docs/feature-map.md, docs-site/feature-map.md, docs-site/command-reference.md |
| `gira feature for` | `managed_delivery` | `none` | gira feat for | `read` | `stable_json` | none | docs/feature-map.md, docs-site/feature-map.md, docs-site/command-reference.md |
| `gira feature list` | `managed_delivery` | `none` | gira feat list | `read` | `stable_json` | none | docs/feature-map.md, docs-site/feature-map.md, docs-site/command-reference.md |
| `gira goal finish` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | posts an idempotent goal finish receipt; explicit --terminal done may normalize labels and close the goal, while explicit --terminal human_review preserves blocker handoff | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira goal graph` | `advanced_orchestration` | `typed_work_graph_planning_engine` | none | `apply_mutation` | `stable_json` | compiles read-only by default; --apply lowers fingerprint-approved child actions and posts a receipt | docs/goal-operating-model.md, docs/pm-operating-policy.md, docs-site/command-reference.md |
| `gira goal handoff` | `advanced_orchestration` | `advanced_goal_context_builder` | none | `read` | `stable_json` | none | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira goal new` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | creates a GitHub issue with Goal Mode operating sections; --dry-run previews payload, labels, and approval evidence | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira goal next` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira goal plan` | `advanced_orchestration` | `goal_plan_bullet_planning_engine` | none | `apply_mutation` | `stable_json` | creates linked child tickets from reviewed goal-plan proposals when run with --apply; --dry-run previews the same plan | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira goal report` | `advanced_orchestration` | `none` | gira goal dossier | `read` | `stable_json` | none | docs/goal-operating-model.md, docs-site/goal-mode.md, docs-site/command-reference.md |
| `gira goal status` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira guide` | `assist` | `none` | gira docs | `read` | `none` | none | README.md, docs-site/quickstart.md, docs-site/agent-operator-skill.md |
| `gira init` | `managed_delivery` | `none` | none | `dry_run_mutation` | `stable_json` | plans onboarding prerequisites and next steps without mutating; apply mode is not available in this slice | README.md, docs-site/quickstart.md, docs-site/global-config.md |
| `gira jira doctor` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira jira export` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | writes Jira-friendly export artifacts to the requested output path | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira jira import` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | creates GitHub issues from Jira import sources; --dry-run previews created and skipped issues | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira jira init` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | writes reviewed non-secret Jira provider config; --dry-run previews discovered config | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira jira mirror` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | creates or reuses a GitHub mirror issue; --dry-run previews mirror resolution | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira jira transition` | `supporting` | `none` | none | `dry_run_mutation` | `stable_json` | plans Jira transition reachability only; adapters must not treat it as Jira mutation approval | README.md, docs/jira-primary-provider.md, docs-site/jira-primary-provider.md |
| `gira mcp doctor` | `supporting` | `none` | none | `read` | `stable_json` | none | docs/mcp-authentication-interface.md, docs-site/command-reference.md |
| `gira mcp serve` | `supporting` | `none` | none | `read` | `none` | none | docs/mcp-read-only-surface.md, docs/mcp-agent-workflow-best-practices.md, docs-site/command-reference.md |
| `gira milestone assign` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | assigns selected issues to a milestone; --dry-run previews issue updates | docs-site/sprint-release.md, docs-site/ticket-workflow.md |
| `gira milestone list` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs-site/sprint-release.md, docs-site/ticket-workflow.md |
| `gira milestone new` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | creates a GitHub milestone; --dry-run previews payload and target repo | docs-site/sprint-release.md, docs-site/ticket-workflow.md |
| `gira milestone plan` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | selects and assigns candidate tickets; --dry-run previews candidate set and mutations | docs-site/sprint-release.md, docs-site/ticket-workflow.md |
| `gira milestone status` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs-site/sprint-release.md, docs-site/ticket-workflow.md |
| `gira ops limit` | `supporting` | `none` | none | `read` | `stable_json` | none | docs/github-api-limits.md, docs/workflow-cost-profiles.md, docs/command-surface-boundary.md, docs-site/api-limits.md, docs-site/cost-profiles.md, docs-site/command-surface.md, docs-site/command-reference.md |
| `gira ops sync` | `supporting` | `none` | gira sync | `apply_mutation` | `none` | syncs labels, milestones, and optional bootstrap issues; --dry-run previews changes | README.md, docs-site/quickstart.md, docs/global-config-registry.md |
| `gira pm accept` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | persists an evidence-mapped PM acceptance result and typed learning transition; dry-run rejects delivery proxies for outcome validation | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm bootstrap` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/v3-pm-harness-release-readiness.md, docs-site/command-reference.md |
| `gira pm compile` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm conformance` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/v3-pm-harness-release-readiness.md, docs-site/command-reference.md |
| `gira pm context` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm discovery` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm measure` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm observe` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-operating-policy.md, docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira pm qa` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm record` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | appends a typed GitHub issue comment; --dry-run validates idempotency, privacy, and history resolution | docs/pm-operating-policy.md, docs/pm-skill.md, docs-site/command-reference.md |
| `gira pm replan` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | applies fingerprint-approved safe graph mutations and durable override/replan receipts; irreversible actions remain residual decisions | docs/pm-operating-policy.md, docs/goal-operating-model.md, docs-site/command-reference.md |
| `gira pm spec` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/pm-skill.md, docs-site/command-reference.md |
| `gira projects sync` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes GitHub Project item and status fields for configured repo issues; --dry-run previews them | README.md, docs/project-sync-capability-gating.md, docs-site/global-config.md |
| `gira queue handoff` | `advanced_orchestration` | `advanced_workspace_selector` | none | `read` | `stable_json` | none | docs/workspace.md, docs/agent-handoff-queue.md, docs-site/agent-handoff-queue.md, docs-site/command-reference.md |
| `gira queue list` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/workspace.md, docs/agent-handoff-queue.md, docs-site/agent-handoff-queue.md, docs-site/command-reference.md |
| `gira queue next` | `advanced_orchestration` | `none` | none | `read` | `stable_json` | none | docs/workspace.md, docs/agent-handoff-queue.md, docs-site/agent-handoff-queue.md, docs-site/command-reference.md |
| `gira queue take` | `advanced_orchestration` | `none` | none | `apply_mutation` | `stable_json` | delegates to ticket start for a handoff-safe queue item; --dry-run previews selection, handoff readiness, and ticket start | docs/workspace.md, docs/agent-handoff-queue.md, docs-site/agent-handoff-queue.md, docs-site/command-reference.md |
| `gira release readiness` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs/v2-release-readiness.md, docs-site/sprint-release.md |
| `gira repo migrate` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes global registry files; --dry-run previews entries | docs/global-config-registry.md, docs-site/global-config.md |
| `gira repo register` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes global registry files; --dry-run previews entries | docs/global-config-registry.md, docs-site/global-config.md |
| `gira report backlog-health` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report changelog` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report delivery-status` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report milestone` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report portfolio` | `assist` | `none` | none | `read` | `none` | none | README.md, docs/visual-portfolio-report.md, docs-site/command-reference.md |
| `gira report qa-checklist` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report release-notes` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report schedule` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report wbs` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira report weekly` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/command-reference.md |
| `gira run collect` | `supporting` | `none` | none | `read` | `stable_json` | none | docs/local-runtime-projection-storage.md, docs-site/command-reference.md |
| `gira run complete` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | stores an externally executed run result and marks the run completed in private local state; --dry-run previews without writing | docs/finish-review-policy.md, docs/local-runtime-projection-storage.md, docs-site/command-reference.md |
| `gira run receipt` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | posts one COMMENTED PR review carrying a gira:independent-review/v1 receipt pinned to the reviewed head/base after checking the committed recorded-review policy; --dry-run previews the body and never posts | docs/finish-review-policy.md, docs/local-runtime-projection-storage.md, docs-site/command-reference.md |
| `gira run start` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | writes private local run manifests and optionally starts Codex; --dry-run previews local files | docs/local-runtime-projection-storage.md, docs-site/command-reference.md |
| `gira run status` | `supporting` | `none` | none | `read` | `stable_json` | none | docs/local-runtime-projection-storage.md, docs-site/command-reference.md |
| `gira setup global` | `supporting` | `none` | none | `apply_mutation` | `stable_json` | writes global config and repo registry files; --dry-run previews file changes | README.md, docs/global-config-registry.md, docs-site/global-config.md, docs/workspace.md |
| `gira sprint close` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes sprint iteration and rollover state to GitHub; --dry-run previews changes | docs-site/sprint-release.md, docs-site/command-reference.md |
| `gira sprint plan` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes sprint iteration and rollover state to GitHub; --dry-run previews changes | docs-site/sprint-release.md, docs-site/command-reference.md |
| `gira sprint rollover` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes sprint iteration and rollover state to GitHub; --dry-run previews changes | docs-site/sprint-release.md, docs-site/command-reference.md |
| `gira sprint start` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes sprint iteration and rollover state to GitHub; --dry-run previews changes | docs-site/sprint-release.md, docs-site/command-reference.md |
| `gira stats pulse` | `assist` | `none` | none | `read` | `stable_json` | none | docs/task-momentum-loop.md, docs/closure-funnel-stats.md, docs-site/task-momentum-loop.md, docs-site/closure-funnel-stats.md |
| `gira stats repo` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs/closure-funnel-stats.md, docs-site/closure-funnel-stats.md |
| `gira stats workspace` | `assist` | `none` | none | `unsupported` | `planned` | none | docs/closure-funnel-stats.md, docs-site/closure-funnel-stats.md |
| `gira status` | `assist` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/quickstart.md, docs-site/command-reference.md |
| `gira ticket checks` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket finish` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | may merge the linked PR, post receipts, normalize labels, and close the issue; Draft PR apply stops after ready transition, and --dry-run warns before merge or remote branch deletion | README.md, docs/finish-readiness-contract.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket handoff` | `managed_delivery` | `canonical_single_issue_agent_entry_point` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs-site/command-reference.md, docs/dogfood.md |
| `gira ticket list` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md |
| `gira ticket new` | `managed_delivery` | `none` | gira new, gira t new, gira t n | `apply_mutation` | `stable_json` | creates a GitHub issue, may set a native parent, and may optionally start it; --dry-run previews issue body, labels, and parent plan | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket note` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | posts issue or PR comments; --dry-run previews resolved targets and rendered note | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket parent` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | sets or clears a native GitHub sub-issue parent; read mode shows the current parent and mutation modes require --dry-run or --apply | README.md, docs/command-surface-boundary.md |
| `gira ticket pr` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | creates or validates a linked PR with optional final title/body; --dry-run previews final title, body, and branch binding | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket prompt` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket review` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs-site/command-reference.md, docs/dogfood.md |
| `gira ticket self-review` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | posts a self-review check note to the linked PR; --dry-run previews the rendered note and approval evidence | docs-site/ticket-workflow.md, docs-site/command-reference.md, docs/dogfood.md |
| `gira ticket start` | `managed_delivery` | `none` | gira start | `apply_mutation` | `stable_json` | applies a branch strategy, records lifecycle state, and moves the issue to in-progress; --dry-run previews readiness | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket status` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket supersede` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | creates a replacement ticket, posts cross-links, and closes the original; --dry-run previews all planned mutations | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket transition` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | sets the declared status label and closes (completed) or reopens the issue as the target status category requires; --dry-run previews | docs/workflow-model.md |
| `gira ticket view` | `managed_delivery` | `none` | gira ticket show | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira ticket wait` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/ticket-workflow.md, docs/dogfood.md |
| `gira upgrade` | `supporting` | `none` | gira update | `read` | `stable_json` | none | README.md, docs-site/install.md |
| `gira version` | `supporting` | `none` | none | `read` | `stable_json` | none | README.md, docs-site/install.md |
| `gira work pr` | `compatibility` | `none` | none | `apply_mutation` | `stable_json` | creates or updates the linked PR and review status; --dry-run previews | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira work start` | `compatibility` | `none` | none | `apply_mutation` | `stable_json` | applies branch and status changes after readiness checks; --dry-run previews | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira work status` | `compatibility` | `none` | none | `read` | `stable_json` | none | docs-site/ticket-workflow.md, docs/cli-mcp-workflow-parity.md |
| `gira workspace backlog` | `managed_delivery` | `none` | gira workspace list | `read` | `stable_json` | none | docs/workspace.md, docs-site/workspace.md |
| `gira workspace capability` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs/workspace.md, docs-site/workspace.md |
| `gira workspace init` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | writes workspace config and optional global registry entries; --dry-run previews files | docs/workspace.md, docs-site/workspace.md, docs-site/global-config.md |
| `gira workspace project adopt` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | records an existing GitHub Project in workspace config; --dry-run previews | docs/workspace.md, docs-site/workspace.md |
| `gira workspace project plan` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs/workspace.md, docs-site/workspace.md |
| `gira workspace repos sync` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | updates workspace repo allowlist; --dry-run previews selected repositories | docs/global-config-registry.md, docs-site/global-config.md, docs/workspace.md |
| `gira workspace status` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | README.md, docs/workspace.md, docs-site/global-config.md |
| `gira workspace sync` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | syncs Gira metadata across inbox and execution repos; --dry-run previews changes | docs/workspace.md, docs-site/workspace.md |
| `gira workspace ticket new` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | creates an inbox issue immediately when routing is not requested; --dry-run and --apply apply only to routing to an execution repo | docs/workspace.md, docs-site/workspace.md |
| `gira workspace ticket route` | `managed_delivery` | `none` | none | `apply_mutation` | `stable_json` | routes an inbox ticket to an execution repo; --dry-run previews | docs/workspace.md, docs-site/workspace.md |
| `gira workspace validate` | `managed_delivery` | `none` | none | `read` | `stable_json` | none | docs/workspace.md, docs-site/workspace.md |
