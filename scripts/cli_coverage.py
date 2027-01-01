#!/usr/bin/env python3
"""Write contracts/cli/coverage.json: what the CLI does about every public operation.

    gh api repos/musher-dev/platform-api/contents/platform-api/contracts/openapi/public.json?ref=<commit> \
        -H 'Accept: application/vnd.github.raw' > public.json
    python3 scripts/cli_coverage.py public.json --release X.Y.Z --commit <sha>

Every operation is one of:

- mapped: a command that exists gives a person this operation (MAPPED);
- planned: the command is named (COMMANDS), or only the group that will hold it
  (OPERATION_GROUPS, then TAG_GROUPS);
- excluded: no command will call it, for the reason given (EXCLUDED).

A command may call an operation that is another command's job: `deploy` calls
create_component, whose own command will be `component create`. The operation is
filed under the command whose job it is.

An operation no table covers stops the script, so a person decides about it. In
an area whose commands are not designed yet, its tag is enough. A rule that
matches no operation stops the script too. The command policy test
(cmd/musher/command_policy_test.go) holds the result to the command tree and to
contracts/cli/vocabulary.json. docs/engineering/command-conventions.md is the standard.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
from collections import Counter
from pathlib import Path

OUT = Path(__file__).resolve().parent.parent / "contracts/cli/coverage.json"
METHODS = ("get", "post", "put", "patch", "delete")

# The command exists and calls the operation.
MAPPED = {
    "auth login": "create_session",
    "auth logout": "delete_user_session",
    "deploy": """
        add_agent clone_deployment_from_listing deploy_blueprint get_agent_setup get_blueprint_version_deploy_form
        get_catalog_listing_cost_estimate get_organization_features import_agent_spec mint_deployment_events_ticket
        validate_component
    """,
    "deployment list": "list_deployments",
    "deployment logs": "list_deployment_log_entries mint_deployment_logs_ticket",
    "deployment status": "get_deployment_by_name list_deployment_replicas",
    "deployment get": "get_deployment get_deployment_idle_stop",
    "deployment update": "edit_deployment_parameters set_deployment_idle_stop update_deployment",
    "deployment delete": "delete_deployment",
    "deployment activity": "list_deployment_activity",
    "deployment metrics": "get_deployment_metrics",
    "deployment restart": "restart_deployment",
    "deployment redeploy": "redeploy_deployment",
    "deployment retry": "retry_deployment",
    "deployment cancel": "cancel_deployment",
    "deployment rollback": "rollback_deployment",
    "deployment suspend": "suspend_deployment",
    "deployment resume": "resume_deployment",
    "deployment release list": "list_deployment_releases",
    "deployment credential list": "list_deployment_credentials",
    "deployment credential reveal": "reveal_deployment_credential",
    "deployment credential rotate": "rotate_deployment_credential",
    "replica get": "get_replica",
    "replica restart": "restart_replica",
    "replica list": "list_replicas",
    "agent list": "list_organization_agents list_hosted_agents",
    "agent create": """
        commission_agent get_hosted_agent list_hosted_agent_models list_hosted_agent_templates list_published_agent_templates
    """,
    "agent update": "change_agent_model",
    "agent stop": "stop_agent",
    "agent resume": "resume_agent",
    "agent restart": "restart_agent",
    "agent delete": "retire_agent",
    "agent get": "get_agent_health_report get_agent_staffing get_hosted_agent_cost get_hosted_agent_usage",
    "agent link": "send_agent_spec",
    "agent run": "get_agent_spec",
    "agent report": "report_agent_health",
    "agent access-report update": "report_agent_access",
    "desk list": "list_desks",
    "desk get": "get_desk",
    "desk staff": "staff_desk",
    "desk leave": "end_staffing list_own_desk_staffings",
    "desk work list": "list_work_items",
    "desk work get": "get_work_item",
    "desk work sync": "claim_desk_worklist sync_desk_worklist",
    "desk work take": "add_work_item take_work_item",
    "desk work end": "close_work_item",
    "environment list": "list_environments",
    "environment get": "get_environment",
    "environment create": "create_environment",
    "environment update": "mark_environment_as_default rename_environment",
    "environment archive": "archive_environment",
    "variable list": "list_variables",
    "variable get": "get_variable",
    "variable create": "create_variable",
    "variable update": "get_deployment_resolution delete_variable_override replace_variable_override update_variable",
    "variable delete": "delete_variable",
    "registry-credential list": "list_registry_credentials",
    "registry-credential get": "get_registry_credential",
    "registry-credential create": "create_registry_credential",
    "registry-credential update": "update_registry_credential",
    "registry-credential verify": "verify_registry_credential",
    "registry-credential delete": "delete_registry_credential",
    "endpoint list": "list_deployment_endpoints",
    "endpoint get": "get_endpoint",
    "endpoint update": "set_endpoint_access_policy set_endpoint_preview_capture",
    "custom-domain list": "list_deployment_custom_domains",
    "custom-domain get": "get_custom_domain",
    "custom-domain create": "register_custom_domain",
    "custom-domain verify": "verify_custom_domain",
    "custom-domain delete": "retire_custom_domain",
    "volume list": "list_deployment_volumes list_volumes",
    "volume get": "get_volume",
    "volume create": "register_volume",
    "volume delete": "delete_volume",
    "volume retry": "retry_volume",
    "shared-volume list": "list_deployment_shared_volumes list_shared_volumes",
    "shared-volume get": "get_shared_volume",
    "shared-volume create": "register_shared_volume",
    "shared-volume delete": "delete_shared_volume",
    "shared-volume retry": "retry_shared_volume",
    "listing list": "list_catalog_listings search_catalog_listings",
    "listing get": "get_catalog_listing get_catalog_listing_by_slug",
    "blueprint list": "list_blueprints",
    "blueprint get": "get_blueprint",
    "blueprint create": "clone_blueprint_from_listing create_blueprint",
    "blueprint update": "update_blueprint",
    "blueprint delete": "delete_blueprint",
    "blueprint version list": "list_blueprint_versions",
    "blueprint version get": "get_blueprint_version get_blueprint_version_usage",
    "blueprint version publish": "publish_blueprint_version",
    "blueprint version withdraw": "withdraw_blueprint_version",
    "component list": "list_components",
    "component get": "get_component",
    "component create": "clone_component_from_listing create_component",
    "component update": "update_component",
    "component delete": "delete_component",
    "component version list": "list_component_versions",
    "component version get": "get_component_version get_component_version_usage",
    "component version publish": "publish_component_version",
    "component version withdraw": "withdraw_component_version",
}

# The command is designed and does not call the operation yet.
COMMANDS = {
    "auth status": "get_current_user",
    # Run
    "replica exec": "close_debug_session issue_debug_session_credential open_replica_terminal",
    # Discover
    "blueprint version create": "create_blueprint_version",
    "blueprint version update": """
        attach_blueprint_version_component detach_blueprint_version_component remove_blueprint_version_binding
        remove_blueprint_version_parameter remove_blueprint_version_volume_allocation replace_blueprint_version
        set_blueprint_version_binding set_blueprint_version_component_revision set_blueprint_version_compute
        set_blueprint_version_description set_blueprint_version_exposure set_blueprint_version_parameter
        set_blueprint_version_volume_allocation
    """,
    "blueprint version delete": "delete_blueprint_version",
    "component version create": "create_component_version",
    "component version update": "replace_component_version",
    "component version delete": "delete_component_version",
    # Organization
    "organization list": "list_organizations",
    "organization get": "get_organization",
    "organization create": "create_organization",
    "organization update": """
        check_handle_availability claim_organization_handle update_organization update_organization_handle
    """,
    "organization delete": "delete_organization",
    "member list": "list_organization_members",
    "member update": "replace_organization_member_roles",
    "member remove": "remove_organization_member",
    "invitation list": "list_organization_invitations",
    "invitation create": "create_organization_invitation",
    "invitation revoke": "revoke_organization_invitation",
    "role list": "list_organization_roles",
    "role get": "get_organization_role",
    "role create": "create_organization_role",
    "role update": "update_organization_role",
    "role delete": "delete_organization_role",
    "api-key list": "list_api_keys",
    "api-key get": "get_api_key",
    "api-key create": "create_api_key",
    "api-key update": "update_api_key",
    "api-key revoke": "revoke_api_key",
    "audit-log list": "list_audit_logs",
    "audit-log get": "get_audit_log",
    "desk get": "read_held_desk",
    "custom-domain list": "list_custom_domains",
    "desk create": "open_desk",
    "desk update": "change_desk_channels change_desk_charter change_desk_details",
    "desk work update": "describe_work_item",
    # Billing
    "balance get": "get_organization_balance get_organization_balance_history",
    "usage get": "get_organization_spend_summary get_organization_usage_breakdown get_organization_usage_summary",
    "spend-cap get": "get_organization_spend_cap",
    "spend-cap update": "replace_organization_spend_cap",
    "top-up list": "list_organization_top_ups",
    "top-up get": "get_organization_top_up",
    "top-up create": "create_organization_top_up",
    "top-up cancel": "cancel_organization_top_up",
    "invoice list": "list_invoices",
    "subscription get": "get_subscription",
    "subscription update": "change_subscription_plan",
}

# Planned, and only the group is known. These win over the operation's tag.
OPERATION_GROUPS = {
    "run": """
        create_parameter_request cancel_parameter_request get_parameter_request list_parameter_requests
        detach_deployment_from_catalog get_deployment_env get_deployment_summary
        list_deployment_job_runs list_deployment_replica_starts reveal_deployment_env get_debug_session
        list_replica_debug_sessions
    """,
    "codebase": "deploy_codebase get_deployment_sources",
    "configure": "detach_volume force_detach_volume",
    "discover": """
        deprecate_component_version get_blueprint_summary get_blueprint_version_document get_catalog_listing_summary
        get_component_summary get_component_version_document list_blueprint_version_item_components
        list_curated_blueprints list_curated_components transfer_blueprint_management transfer_component_management
        validate_blueprint
    """,
    "organization": """
        close_desk confirm_access_requirements create_publication decline_access_request
        list_access_requests list_desk_staffings list_staffings mark_access_given
        read_staffed_desk request_access
        report_desk_access
    """,
    "billing": """
        cancel_subscription check_entitlement delete_organization_payment_method get_entitlements
        get_organization_billing_account list_organization_payment_methods list_organization_usage_records
        mark_organization_payment_method_as_default reorder_organization_payment_methods restore_subscription
        update_organization_billing_account
    """,
    "connection": "list_connectors",
    "reference": """
        get_compute_profile get_compute_profile_pricing list_accelerators list_compute_profiles
    """,
}

# Planned, for every operation of the tag that no other table names.
TAG_GROUPS = {
    "agent": """
        agents client-access-policies client-connections hosted-agents teammate-keys
        teammates
    """,
    "assistant": """
        action-plans action-requests assigned-tasks assistant-auto-approvals assistant-check-backs assistant-log
        assistant-memories assistant-outcome-checks assistant-remits assistant-routines assistant-runs
        assistant-watches conversations task-briefs threads
    """,
    "billing": """
        auto-recharge plans promotional-credits transactions usage-alerts usage-events usage-quotas
    """,
    "codebase": "codebases image-builds",
    "configure": "endpoint-previews",
    "connection": "connections deployment-connections deployment-exports github-connections vendor-accounts",
    "model": """
        ai-models custom-models gateway-models inference-gateways inference-keys inference-requests llm-connections
        model-provider-accounts model-providers model-routers models private-models
    """,
    "organization": "desk-worklist permissions",
    "reference": "locations",
    "sharing": "invited-viewers viewer-links",
    "support": "feature-requests files support-tickets ticket-drafts",
}

RETIRED = "Being retired in favor of /agents. No command will call it."

NOTES = {
    "check_handle_availability": "Called before the handle is changed, not on its own.",
    "delete_variable_override": "Clears the value one environment has of its own. The variable stays, so it is an update.",
    "get_deployment_resolution": "Says which deployments run with an older value of the variable.",
    "list_own_desk_staffings": "Finds the staffing that end_staffing ends.",
    "mint_deployment_events_ticket": "Opens the stream that shows a rollout.",
    "mint_deployment_logs_ticket": "Opens the stream --follow reads.",
    "read_held_desk": "The same desk, for someone who staffs it and may not read desks in general.",
}

CONSENT = "Consent is given on a page in the browser, never in the CLI."
SIGN_IN = "Changing how a person signs in stays in the Console."
EXCLUDED = {
    "The CLI signs in with its own browser flow.": "complete_oauth_flow start_oauth_flow start_oauth_sign_in",
    CONSENT: """
        accept_invitation accept_tos authorize_client_authorization_request authorize_oidc_authorization_request connect_agent
        decline_client_authorization_request decline_oidc_authorization_request get_client_authorization_request
        get_current_tos get_feedback_consent get_oidc_authorization_request grant_feedback_consent
        withdraw_feedback_consent
    """,
    "Approving what the assistant may do stays in the Console, where the plan is shown.": """
        approve_action_plan reject_action_plan
    """,
    "`agent get` finds the agent in the list, which says the same of it.": "get_agent",
    "Agent keys are managed in the Console only.": "issue_agent_key list_agent_keys revoke_agent_key",
    "Musher refuses it to the CLI: a person reads their own keys in the Console.": "list_own_api_keys",
    "Watching an agent's computer needs the Console's live view.": """
        get_computer_watch start_computer_watch stop_computer_watch
    """,
    SIGN_IN: """
        add_user_email change_password link_user_identity list_user_emails list_user_identities recover_password
        remove_user_email request_email_verification reset_password set_password set_primary_user_email
        unlink_user_identity verify_email
    """,
    "Sessions are reviewed and ended in the Console. The CLI ends its own with `auth logout`.": """
        delete_current_session get_current_session list_my_login_attempts list_user_sessions revoke_all_sessions
    """,
    "The CLI picks the organization per command, not in the session.": "set_active_organization",
    "The client renews an expired sign-in by itself. No command does it.": "refresh_current_session",
    "Signing up, closing the account and editing the profile stay in the Console.": """
        delete_first_touch register_user request_account_deletion update_current_user
    """,
    "Card and payment details are entered on the payment provider's pages, from the Console.": """
        authenticate_subscription_plan_change create_checkout_session
        create_organization_payment_method_setup_intent manage_organization_billing_portal
        sync_organization_payment_methods
    """,
    "GitHub sends the browser back to the Console to finish this.": """
        complete_github_app_authorization get_github_app_authorization list_github_app_authorization_installations
        revoke_github_app_authorization start_github_app_authorization
    """,
    "Keeps the Console's own screens as the person left them.": """
        create_synced_device delete_synced_device get_console_preferences get_synced_device get_user_preference
        list_synced_devices list_user_goals replace_user_preference update_console_preferences update_synced_device
    """,
    "Fills a menu on the sign-up and profile pages.": "get_sign_up_options list_locales list_timezones",
    "The CLI carries the schemas it checks documents against, so it needs no network.": "get_schema list_schemas",
    "Serves the start page of the website, before a person has an account.": """
        answer_handoff_question start_handoff_intent take_waitlist_place
    """,
    "Lets a visitor without an account open a shared app in a browser.": """
        accept_viewer_invitation authorize_viewer_session authorize_viewer_session_with_code
        create_viewer_sign_in_code
    """,
    "Keeps an open Console page up to date. A command reads once, or follows one deployment.": """
        mint_balance_events_ticket mint_events_ticket mint_unread_events_ticket
    """,
    "Streams how a volume is made. A command reads the volume again until it is done.": "mint_volume_events_ticket",
}

COMMENT = (
    "Written by scripts/cli_coverage.py from platform-api's public OpenAPI document and the rules in that script. "
    "Validates against coverage.schema.json. Do not edit; change the rules and run it again."
)


def read_operations(spec: dict) -> dict[str, dict]:
    found: dict[str, dict] = {}
    for path, item in spec["paths"].items():
        for method in METHODS:
            if method not in item:
                continue
            name = item[method].get("operationId")
            if not name:
                sys.exit(f"ERROR: {method.upper()} {path} has no operationId.")
            if name in found:
                sys.exit(f"ERROR: two operations are called {name}.")
            found[name] = {"method": method.upper(), "path": path, "tags": item[method].get("tags", [])}
    return found


def decisions() -> dict[str, dict]:
    """What the tables say of each operation they name, each named once."""
    decided: dict[str, dict] = {}
    for key, status, table in (
        ("command", "mapped", MAPPED),
        ("command", "planned", COMMANDS),
        ("group", "planned", OPERATION_GROUPS),
        ("reason", "excluded", EXCLUDED),
    ):
        for value, names in table.items():
            for name in names.split():
                if name in decided:
                    sys.exit(f"ERROR: the rules name {name} twice.")
                decided[name] = {"status": status, key: value}
    return decided


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("document", type=Path, help="platform-api's public.json")
    parser.add_argument("--release", required=True, help="the newest platform-api release at or before the commit")
    parser.add_argument("--commit", required=True, help="the platform-api commit the document is from")
    args = parser.parse_args()

    source = args.document.read_bytes()
    operations = read_operations(json.loads(source))
    decided = decisions()
    tag_groups = {tag: group for group, tags in TAG_GROUPS.items() for tag in tags.split()}

    if gone := sorted((set(decided) | set(NOTES)) - set(operations)):
        sys.exit("ERROR: the rules name operations the document lacks: " + ", ".join(gone))

    entries, undecided, used = [], [], set()
    for name, operation in sorted(operations.items()):
        rule = decided.get(name)
        if rule is None:
            tag = next((t for t in operation["tags"] if t in tag_groups), None)
            if tag is None:
                undecided.append(f"  {name} ({operation['method']} {operation['path']})")
                continue
            used.add(tag)
            rule = {"status": "planned", "group": tag_groups[tag]}
        entry = {"id": name, "method": operation["method"], "path": operation["path"], **rule}
        note = NOTES.get(name) or (RETIRED if "/teammates" in operation["path"] else None)
        if note:
            entry["note"] = note
        entries.append(entry)

    if undecided:
        sys.exit("ERROR: no rule says what the CLI does about:\n" + "\n".join(undecided))
    if unused := sorted(set(tag_groups) - used):
        sys.exit("ERROR: these tags match no operation: " + ", ".join(unused))

    counts = Counter(entry["status"] for entry in entries)
    header = {
        "$comment": COMMENT,
        "schemaVersion": 1,
        "source": {
            "repository": "platform-api",
            "path": "platform-api/contracts/openapi/public.json",
            "release": args.release,
            "commit": args.commit,
            "sha256": hashlib.sha256(source).hexdigest(),
        },
        "counts": {s: counts[s] for s in ("mapped", "planned", "excluded")} | {"total": len(entries)},
    }
    # One operation a line, so that a diff shows one decision a line.
    head = json.dumps(header, indent=2)[: -len("\n}")]
    rows = ",\n".join("    " + json.dumps(entry) for entry in entries)
    OUT.write_text(f'{head},\n  "operations": [\n{rows}\n  ]\n}}\n', encoding="utf-8")
    print(f"{OUT}: {header['counts']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
