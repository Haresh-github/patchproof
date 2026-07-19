"use strict";

// PatchProof local verification-history dashboard client.
//
// This script only ever reads data from the read-only /api/* endpoints on
// this same origin and renders it using textContent / DOM element creation.
// It never assigns evidence-derived values into raw HTML markup, so an
// evidence field containing HTML or script content can never be
// interpreted as markup.

(function () {
  var state = {
    runs: [],
    filteredRuns: [],
    selectedRunID: null,
  };

  function el(tag, options) {
    var node = document.createElement(tag);
    options = options || {};
    if (options.className) {
      node.className = options.className;
    }
    if (options.text !== undefined && options.text !== null) {
      node.textContent = String(options.text);
    }
    if (options.attrs) {
      Object.keys(options.attrs).forEach(function (key) {
        node.setAttribute(key, options.attrs[key]);
      });
    }
    return node;
  }

  function clear(node) {
    while (node.firstChild) {
      node.removeChild(node.firstChild);
    }
  }

  function fetchJSON(url) {
    return fetch(url, { headers: { Accept: "application/json" } }).then(function (response) {
      if (!response.ok) {
        return response
          .json()
          .catch(function () {
            return { error: "request failed with status " + response.status };
          })
          .then(function (body) {
            throw new Error((body && body.error) || "request failed with status " + response.status);
          });
      }
      return response.json();
    });
  }

  function displayValue(value) {
    if (value === undefined || value === null || value === "") {
      return "\u2014";
    }
    return value;
  }

  function statusClass(prefix, status) {
    if (!status) {
      return "";
    }
    return prefix + "-" + String(status).toLowerCase().replace(/[^a-z0-9]+/g, "_");
  }

  // ---- Summary cards ----

  function renderSummary(runs) {
    var passed = 0;
    var failed = 0;
    var policyFailed = 0;
    var runtimeObserved = 0;

    runs.forEach(function (run) {
      if (run.status === "passed" || run.status === "matched") {
        passed++;
      } else {
        failed++;
      }
      if (run.policy_status === "failed") {
        policyFailed++;
      }
      if (run.runtime_observation_enabled) {
        runtimeObserved++;
      }
    });

    document.getElementById("summary-total").textContent = String(runs.length);
    document.getElementById("summary-passed").textContent = String(passed);
    document.getElementById("summary-failed").textContent = String(failed);
    document.getElementById("summary-policy-failed").textContent = String(policyFailed);
    document.getElementById("summary-runtime-observed").textContent = String(runtimeObserved);
  }

  // ---- Filters ----

  function populateStatusFilter(runs) {
    var select = document.getElementById("status-filter");
    var previous = select.value;
    var statuses = Array.from(
      new Set(
        runs
          .map(function (run) {
            return run.status;
          })
          .filter(Boolean)
      )
    ).sort();

    clear(select);
    select.appendChild(el("option", { text: "All statuses", attrs: { value: "" } }));
    statuses.forEach(function (status) {
      var option = el("option", { text: status, attrs: { value: status } });
      select.appendChild(option);
    });
    if (statuses.indexOf(previous) !== -1) {
      select.value = previous;
    }
  }

  function matchesSearch(run, query) {
    if (!query) {
      return true;
    }
    var haystack = [
      run.run_id,
      run.repository,
      run.resolved_base_commit,
      run.resolved_head_commit,
      run.status,
    ]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return haystack.indexOf(query.toLowerCase()) !== -1;
  }

  function applyFilters() {
    var statusFilter = document.getElementById("status-filter").value;
    var searchQuery = document.getElementById("search-input").value.trim();

    state.filteredRuns = state.runs.filter(function (run) {
      if (statusFilter && run.status !== statusFilter) {
        return false;
      }
      return matchesSearch(run, searchQuery);
    });

    renderRunsTable(state.filteredRuns);
  }

  // ---- Runs table ----

  function renderRunsTable(runs) {
    var tbody = document.getElementById("runs-table-body");
    var emptyState = document.getElementById("empty-state");
    clear(tbody);

    if (runs.length === 0) {
      emptyState.hidden = false;
      return;
    }
    emptyState.hidden = true;

    runs.forEach(function (run) {
      var row = el("tr", { attrs: { "data-run-id": run.run_id } });
      if (run.run_id === state.selectedRunID) {
        row.className = "selected";
      }

      row.appendChild(el("td", { text: displayValue(run.created_at) }));
      row.appendChild(el("td", { text: displayValue(run.run_id) }));
      row.appendChild(el("td", { text: displayValue(run.repository) }));

      var statusCell = el("td", { text: displayValue(run.status) });
      var statusClassName = statusClass("status", run.status);
      if (statusClassName) {
        statusCell.className = statusClassName;
      }
      row.appendChild(statusCell);

      row.appendChild(el("td", { text: displayValue(run.verification_status) }));
      row.appendChild(el("td", { text: displayValue(run.policy_status) }));
      row.appendChild(
        el("td", {
          text: run.runtime_observation_enabled ? displayValue(run.runtime_observation_status) : "not observed",
        })
      );
      row.appendChild(
        el("td", {
          text: run.is_replay ? "replay of " + run.replay_of_run_id : "\u2014",
        })
      );

      row.addEventListener("click", function () {
        selectRun(run.run_id);
      });

      tbody.appendChild(row);
    });
  }

  // ---- Detail view ----

  function renderUnavailable(container, title) {
    clear(container);
    container.appendChild(el("h2", { text: title }));
    container.appendChild(el("p", { className: "unavailable", text: "Not available for this run" }));
  }

  function renderKeyValueSection(container, title, entries) {
    clear(container);
    container.appendChild(el("h2", { text: title }));
    var list = el("dl", { className: "kv-list" });
    entries.forEach(function (entry) {
      list.appendChild(el("dt", { text: entry[0] }));
      list.appendChild(el("dd", { text: displayValue(entry[1]) }));
    });
    container.appendChild(list);
  }

  function renderListSection(container, title, items, emptyText) {
    clear(container);
    container.appendChild(el("h2", { text: title }));
    if (!items || items.length === 0) {
      container.appendChild(el("p", { className: "unavailable", text: emptyText }));
      return;
    }
    var list = el("ul");
    items.forEach(function (item) {
      list.appendChild(el("li", { text: item }));
    });
    container.appendChild(list);
  }

  function renderOverview(detail) {
    var container = document.getElementById("section-overview");
    var overview = detail.overview;
    renderKeyValueSection(container, "Overview", [
      ["Run ID", overview.run_id],
      ["Schema version", overview.schema_version],
      ["Created at", overview.created_at],
      ["Completed at", overview.completed_at],
      ["Duration", overview.duration],
      ["Status", overview.status],
      ["Repository", overview.repository],
      ["Requested base revision", overview.requested_base_revision],
      ["Requested head revision", overview.requested_head_revision],
      ["Resolved base commit", overview.resolved_base_commit],
      ["Resolved head commit", overview.resolved_head_commit],
      ["Is replay", overview.is_replay ? "yes" : "no"],
      ["Replay of run", overview.replay_of_run_id],
    ]);
  }

  function renderGitProvenance(detail) {
    var container = document.getElementById("section-git-provenance");
    if (!detail.git_provenance) {
      renderUnavailable(container, "Git provenance");
      return;
    }
    var provenance = detail.git_provenance;
    renderKeyValueSection(container, "Git provenance", [
      ["Resolved image reference", provenance.resolved_image_reference],
      ["Image ID", provenance.image_id],
      ["Image digest", provenance.image_digest],
      ["Docker version", provenance.docker_version],
    ]);
  }

  function renderChangedFiles(detail) {
    var container = document.getElementById("section-changed-files");
    clear(container);
    container.appendChild(el("h2", { text: "Changed files" }));
    var files = detail.changed_files || [];
    if (files.length === 0) {
      container.appendChild(el("p", { className: "unavailable", text: "No changed files recorded" }));
      return;
    }
    var table = el("table");
    var thead = el("thead");
    var headRow = el("tr");
    ["Status", "Path", "Old path"].forEach(function (label) {
      headRow.appendChild(el("th", { text: label }));
    });
    thead.appendChild(headRow);
    table.appendChild(thead);
    var tbody = el("tbody");
    files.forEach(function (file) {
      var row = el("tr");
      row.appendChild(el("td", { text: displayValue(file.status) }));
      row.appendChild(el("td", { text: displayValue(file.path) }));
      row.appendChild(el("td", { text: displayValue(file.old_path) }));
      tbody.appendChild(row);
    });
    table.appendChild(tbody);
    container.appendChild(table);
  }

  function renderDockerVerification(detail) {
    var container = document.getElementById("section-docker-verification");
    if (!detail.docker_verification) {
      renderUnavailable(container, "Docker verification");
      return;
    }
    var verification = detail.docker_verification;
    renderKeyValueSection(container, "Docker verification", [
      ["Image", verification.image],
      ["Command", verification.command],
      ["Status", verification.status],
      ["Exit code", verification.exit_code],
      ["Timed out", verification.timed_out ? "yes" : "no"],
      ["Duration", verification.duration],
    ]);
  }

  function renderPolicy(detail) {
    var container = document.getElementById("section-policy");
    if (!detail.policy) {
      renderUnavailable(container, "Policy findings");
      return;
    }
    var policy = detail.policy;
    clear(container);
    container.appendChild(el("h2", { text: "Policy findings" }));

    var summaryList = el("dl", { className: "kv-list" });
    [
      ["Status", policy.status],
      ["Warning count", policy.warning_count],
      ["Error count", policy.error_count],
    ].forEach(function (entry) {
      summaryList.appendChild(el("dt", { text: entry[0] }));
      summaryList.appendChild(el("dd", { text: displayValue(entry[1]) }));
    });
    container.appendChild(summaryList);

    if (!policy.findings || policy.findings.length === 0) {
      container.appendChild(el("p", { className: "unavailable", text: "No policy findings recorded" }));
      return;
    }

    var table = el("table");
    var thead = el("thead");
    var headRow = el("tr");
    ["Rule ID", "Severity", "Message", "Affected files"].forEach(function (label) {
      headRow.appendChild(el("th", { text: label }));
    });
    thead.appendChild(headRow);
    table.appendChild(thead);
    var tbody = el("tbody");
    policy.findings.forEach(function (finding) {
      var row = el("tr");
      row.appendChild(el("td", { text: displayValue(finding.rule_id) }));
      row.appendChild(el("td", { text: displayValue(finding.severity) }));
      row.appendChild(el("td", { text: displayValue(finding.message) }));
      row.appendChild(el("td", { text: (finding.affected_files || []).join(", ") || "\u2014" }));
      tbody.appendChild(row);
    });
    table.appendChild(tbody);
    container.appendChild(table);
  }

  function renderImpact(detail) {
    var container = document.getElementById("section-impact");
    if (!detail.impact_analysis) {
      renderUnavailable(container, "Go impact analysis");
      return;
    }
    var impact = detail.impact_analysis;
    clear(container);
    container.appendChild(el("h2", { text: "Go impact analysis" }));
    var summaryList = el("dl", { className: "kv-list" });
    [
      ["Mode", impact.mode],
      ["Fallback to all packages", impact.fallback_to_all_packages ? "yes" : "no"],
      ["Fallback reason", impact.fallback_reason],
      ["Generated test command", impact.generated_test_command],
    ].forEach(function (entry) {
      summaryList.appendChild(el("dt", { text: entry[0] }));
      summaryList.appendChild(el("dd", { text: displayValue(entry[1]) }));
    });
    container.appendChild(summaryList);

    renderInlineList(container, "Directly changed packages", impact.directly_changed_packages);
    renderInlineList(container, "Affected packages", impact.affected_packages);
    renderInlineList(container, "Selected test packages", impact.selected_test_packages);
  }

  function renderInlineList(container, label, items) {
    var wrapper = el("div");
    wrapper.appendChild(el("strong", { text: label + ": " }));
    if (!items || items.length === 0) {
      wrapper.appendChild(el("span", { className: "unavailable", text: "none" }));
    } else {
      wrapper.appendChild(el("span", { text: items.join(", ") }));
    }
    container.appendChild(wrapper);
  }

  function renderRuntimeObservation(detail) {
    var container = document.getElementById("section-runtime-observation");
    if (!detail.runtime_observation) {
      renderUnavailable(container, "Runtime observation");
      return;
    }
    var runtime = detail.runtime_observation;
    clear(container);
    container.appendChild(el("h2", { text: "Runtime observation" }));

    var summaryList = el("dl", { className: "kv-list" });
    [
      ["Enabled", runtime.enabled ? "yes" : "no"],
      ["Backend", runtime.backend],
      ["Status", runtime.status],
      ["Process count", runtime.process_count],
      ["Unique executable paths", (runtime.unique_executable_paths || []).length],
      ["Workspace files accessed", (runtime.workspace_files || []).length],
      ["Network attempt count", runtime.network_attempt_count],
      ["Parse warning count", runtime.parse_warning_count],
    ].forEach(function (entry) {
      summaryList.appendChild(el("dt", { text: entry[0] }));
      summaryList.appendChild(el("dd", { text: displayValue(entry[1]) }));
    });
    container.appendChild(summaryList);

    renderInlineList(
      container,
      "System path categories",
      (runtime.system_path_categories || []).map(function (category) {
        return category.category + " (" + category.count + ")";
      })
    );

    renderInlineList(
      container,
      "Hashed network destinations",
      (runtime.connection_attempts || [])
        .filter(function (attempt) {
          return attempt.destination_hash;
        })
        .map(function (attempt) {
          return attempt.destination_hash + " (" + attempt.result + ")";
        })
    );
  }

  function renderReplay(detail) {
    var container = document.getElementById("section-replay");
    if (!detail.replay) {
      renderUnavailable(container, "Replay comparison");
      return;
    }
    var replay = detail.replay;
    renderKeyValueSection(container, "Replay comparison", [
      ["Replay of run", replay.replay_of_run_id],
      ["Original resolved base commit", replay.original_resolved_base_commit],
      ["Original resolved head commit", replay.original_resolved_head_commit],
      ["Original image identity", replay.original_image_identity],
      ["Replay image identity", replay.replay_image_identity],
      ["Status", replay.status],
      ["Verification status matched", replay.verification_status ? "yes" : "no"],
      ["Verification exit code matched", replay.verification_exit_code ? "yes" : "no"],
      ["Policy status matched", replay.policy_status ? "yes" : "no"],
      ["Overall status matched", replay.overall_status ? "yes" : "no"],
      ["Runtime observation matched", replay.runtime_observation ? "yes" : "no"],
    ]);
  }

  function renderTelemetry(detail) {
    var container = document.getElementById("section-telemetry");
    if (!detail.telemetry) {
      renderUnavailable(container, "Telemetry trace identity");
      return;
    }
    var telemetry = detail.telemetry;
    renderKeyValueSection(container, "Telemetry trace identity", [
      ["Enabled", telemetry.enabled ? "yes" : "no"],
      ["Service name", telemetry.service_name],
      ["Trace ID", telemetry.trace_id],
      ["Root span ID", telemetry.root_span_id],
      ["Export status", telemetry.export_status],
    ]);
  }

  function renderDetail(detail) {
    document.getElementById("detail-placeholder").hidden = true;
    document.getElementById("detail-content").hidden = false;

    renderOverview(detail);
    renderGitProvenance(detail);
    renderChangedFiles(detail);
    renderDockerVerification(detail);
    renderPolicy(detail);
    renderImpact(detail);
    renderRuntimeObservation(detail);
    renderReplay(detail);
    renderTelemetry(detail);
  }

  function selectRun(runID) {
    state.selectedRunID = runID;
    renderRunsTable(state.filteredRuns);
    fetchJSON("/api/runs/" + encodeURIComponent(runID))
      .then(renderDetail)
      .catch(function (err) {
        var container = document.getElementById("section-overview");
        clear(container);
        container.appendChild(el("h2", { text: "Overview" }));
        container.appendChild(el("p", { className: "unavailable", text: "Failed to load run: " + err.message }));
      });
  }

  function renderWarnings(warningCount) {
    var banner = document.getElementById("warning-banner");
    var text = document.getElementById("warning-text");
    if (!warningCount) {
      banner.hidden = true;
      text.textContent = "";
      return;
    }
    banner.hidden = false;
    text.textContent =
      warningCount +
      " archived run" +
      (warningCount === 1 ? "" : "s") +
      " could not be read and " +
      (warningCount === 1 ? "was" : "were") +
      " excluded from the results below.";
  }

  function loadRuns() {
    return fetchJSON("/api/runs").then(function (data) {
      state.runs = data.runs || [];
      state.filteredRuns = state.runs;
      renderSummary(state.runs);
      renderWarnings(data.warning_count || 0);
      populateStatusFilter(state.runs);
      renderRunsTable(state.runs);
    });
  }

  document.addEventListener("DOMContentLoaded", function () {
    document.getElementById("status-filter").addEventListener("change", applyFilters);
    document.getElementById("search-input").addEventListener("input", applyFilters);
    loadRuns().catch(function (err) {
      var tbody = document.getElementById("runs-table-body");
      clear(tbody);
      var row = el("tr");
      var cell = el("td", { text: "Failed to load run history: " + err.message, attrs: { colspan: "8" } });
      row.appendChild(cell);
      tbody.appendChild(row);
    });
  });
})();
