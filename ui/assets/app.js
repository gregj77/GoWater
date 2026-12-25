(function ($) {
  "use strict";

  const API = "/api/v1";
  const POLL_STATUS_MS = 12000;
  const POLL_SLOW_MS = 60000;
  const ENERGY_IMPORT_MAX_W = 11000;   // gauge right half: 0 W → 11 kW import
  const ENERGY_EXPORT_MAX_W = 8000;    // gauge left half: 0 W → 8 kW production
  const ENERGY_HISTORY_LIMIT = 512;    // mirrors service.EnergyHistoryCapacity
  const ENERGY_CHART_MIN_SPAN_W = 500; // keeps a nearly flat series readable
  const ENERGY_CHART_PAD = { top: 12, right: 12, bottom: 22, left: 54 };
  const ENERGY_CHART_COLORS = {
    export: { line: "rgba(52, 211, 153, 0.95)", fill: "rgba(52, 211, 153, 0.16)" },
    import: { line: "rgba(251, 113, 133, 0.95)", fill: "rgba(251, 113, 133, 0.16)" },
    zero: "rgba(148, 180, 214, 0.6)",
    grid: "rgba(148, 180, 214, 0.14)",
    label: "rgba(144, 166, 191, 0.85)",
    hover: "rgba(231, 240, 251, 0.35)"
  };
  const MAX_TEMP_C = 90;

  // Manual debug override rule (DebugRule, bit 7). It is not an automation rule:
  // the Debug card drives it (pot step + relay) and it is hidden from the Rules
  // table, which lists only the automation rules.
  const DEBUG_RULE_NAME = "DEBUG_OVERRIDE";

  const TEMPERATURE_COLOR_STOPS = [
    { at: 0, rgb: [37, 99, 235] },
    { at: 0.25, rgb: [34, 211, 238] },
    { at: 0.5, rgb: [52, 211, 153] },
    { at: 0.7, rgb: [251, 191, 36] },
    { at: 1, rgb: [251, 113, 133] }
  ];

  // ArduinoLog verbosity levels used by the controller debug console
  // (SYSTEM group, holding register 334, 0..6).
  const LOG_LEVEL_OPTIONS = [
    { value: 0, label: "0 · Silent" },
    { value: 1, label: "1 · Fatal" },
    { value: 2, label: "2 · Error" },
    { value: 3, label: "3 · Warning" },
    { value: 4, label: "4 · Notice" },
    { value: 5, label: "5 · Trace" },
    { value: 6, label: "6 · Verbose" }
  ];

  // Mirrors models.ConfigParamSpec. The Go API remains the source of truth for
  // accepted values and ranges; this list only drives the form.
  const CONFIG_GROUPS = [
    {
      key: "minTemp",
      label: "MIN_TEMPERATURE",
      humanLabel: "Minimum temperature",
      rule: "MIN_TEMPERATURE",
      ruleId: 1,
      fields: [
        { param: "trigger", label: "Trigger", path: ["minTemp", "trigger"], min: 0, max: 90, unit: "°C", hint: "Start heating below this temperature." },
        { param: "target", label: "Target", path: ["minTemp", "target"], min: 0, max: 90, unit: "°C", hint: "Heat until the tank reaches this temperature." }
      ]
    },
    {
      key: "highProd",
      label: "HIGH_PRODUCTION_YIELD",
      humanLabel: "High production",
      rule: "HIGH_PRODUCTION_YIELD",
      ruleId: 2,
      fields: [
        { param: "maxTankTemp", label: "Max tank temperature", path: ["highProd", "maxTankTemp"], min: 0, max: 90, unit: "°C", hint: "Upper tank temperature limit." },
        { param: "minRunTime", label: "Minimum run time", path: ["highProd", "minRunTime"], min: 0, max: 255, unit: "min", hint: "Minimum heater run time." },
        { param: "confirmationTime", label: "Confirmation time", path: ["highProd", "confirmationTime"], min: 0, max: 255, unit: "min", hint: "Time before the production state is confirmed." },
        { param: "watchdogTimeout", label: "Watchdog timeout", path: ["highProd", "watchdogTimeout"], min: 0, max: 255, unit: "min", hint: "Watchdog timeout for production." },
        { param: "pvThreshold", label: "PV threshold", path: ["highProd", "pvThreshold"], min: -32768, max: 32767, unit: "W", hint: "PV production threshold." },
        { param: "importLimit", label: "Import limit", path: ["highProd", "importLimit"], min: 0, max: 65535, unit: "W", hint: "Maximum grid import allowed." }
      ]
    },
    {
      key: "hotWaterBoost",
      label: "HOT_WATER_BOOST",
      humanLabel: "Hot water boost",
      rule: "HOT_WATER_BOOST",
      ruleId: 4,
      fields: [
        { param: "target", label: "Target", path: ["hotWaterBoost", "target"], min: 0, max: 90, unit: "°C", hint: "Boiler target requested by the one-shot hot water boost rule (default 65 °C)." }
      ]
    },
    {
      key: "lowTempBoost",
      label: "LOW_TEMPERATURE_BOOST",
      humanLabel: "Low temperature boost",
      rule: "LOW_TEMPERATURE_BOOST",
      ruleId: 16,
      fields: [
        { param: "trigger", label: "Trigger", path: ["lowTempBoost", "trigger"], min: 0, max: 90, unit: "°C", hint: "Boost below this temperature." },
        { param: "target", label: "Target", path: ["lowTempBoost", "target"], min: 0, max: 90, unit: "°C", hint: "Boost target temperature." }
      ]
    },
    {
      key: "display",
      label: "Display zones",
      humanLabel: "Local display thresholds",
      rule: null,
      fields: [
        { param: "topColdMedium", label: "Top cold/medium", path: ["display", "top", "coldMedium"], min: 0, max: 90, unit: "°C", hint: "Upper zone cold/medium boundary." },
        { param: "topMediumHigh", label: "Top medium/high", path: ["display", "top", "mediumHigh"], min: 0, max: 90, unit: "°C", hint: "Upper zone medium/high boundary." },
        { param: "bottomColdMedium", label: "Bottom cold/medium", path: ["display", "bottom", "coldMedium"], min: 0, max: 90, unit: "°C", hint: "Lower zone cold/medium boundary." },
        { param: "bottomMediumHigh", label: "Bottom medium/high", path: ["display", "bottom", "mediumHigh"], min: 0, max: 90, unit: "°C", hint: "Lower zone medium/high boundary." }
      ]
    },
    {
      key: "boiler",
      label: "BOILER_CONTROL",
      humanLabel: "Boiler",
      rule: "BOILER_CONTROL",
      ruleId: 64,
      fields: [
        { param: "sensorTimeoutMin", label: "Sensor timeout", path: ["boiler", "sensorTimeoutMin"], min: 0, max: 255, unit: "min", hint: "Sensor loss timeout." },
        { param: "efficiencyTimeoutMin", label: "Efficiency timeout", path: ["boiler", "efficiencyTimeoutMin"], min: 0, max: 255, unit: "min", hint: "Efficiency monitoring timeout." }
      ]
    },
    {
      key: "system",
      label: "System",
      humanLabel: "Sensor calibration & diagnostics",
      rule: null,
      fields: [
        { param: "topSensorOffset", label: "Top sensor offset", path: ["system", "topSensorOffset"], min: -32768, max: 32767, unit: "°C", step: 0.1, scale: 10, decimals: 1, hint: "Top probe calibration offset, in 0.1 °C steps (signed)." },
        { param: "bottomSensorOffset", label: "Bottom sensor offset", path: ["system", "bottomSensorOffset"], min: -32768, max: 32767, unit: "°C", step: 0.1, scale: 10, decimals: 1, hint: "Bottom probe calibration offset, in 0.1 °C steps (signed)." },
        { param: "logLevel", label: "Log level", path: ["system", "logLevel"], min: 0, max: 6, unit: "", hint: "ArduinoLog verbosity on the controller debug console.", options: LOG_LEVEL_OPTIONS }
      ]
    }
  ];

  // Groups not bound to an automation rule stay in the Configuration card;
  // rule-bound groups are edited inline in the Rules table (gear button).
  const STANDALONE_CONFIG_GROUPS = CONFIG_GROUPS.filter((group) => !group.rule);

  // Config-group bits accepted by POST /watertank/config/reset (CMD_CLEAR_CONFIG,
  // firmware communication_interface.md §4.7): bit0 MinTemp, bit1 HighProd,
  // bit2 HotWaterBoost, bit4 LowTempBoost, bit6 BoilerControl. Legionella has no
  // config group, and the display/system group (bit 16) is not reachable because
  // the adapter writes a 16-bit mask.
  const RESET_BITS = [
    { mask: 1, label: "Minimum temperature" },
    { mask: 2, label: "High production" },
    { mask: 4, label: "Hot water boost" },
    { mask: 16, label: "Low temperature boost" },
    { mask: 64, label: "Boiler control" }
  ];

  const RULE_INFO = {
    MIN_TEMPERATURE: {
      defaultState: "Active",
      description: "Heat-pump minimum temperature. Starts the heat pump when the tank top gets too cold and stops it once the tank is warm again.",
      activation: "Top temperature ≤ configured trigger.",
      reset: "Top temperature ≥ configured target, or when the rule is disabled."
    },
    HIGH_PRODUCTION_YIELD: {
      defaultState: "Active",
      description: "PV-surplus heating. Runs the heat pump on exported solar power to store surplus energy as hot water, within safe temperature and cost limits.",
      activation: "Energy balance ≤ configured PV threshold and top temperature ≤ configured max tank temperature, held for the configured confirmation time.",
      reset: "After the configured minimum run time, when top reaches max or balance reaches import limit. A watchdog stops after the configured timeout.",
      notes: "The watchdog only trips after the minimum run time; brief communication gaps during the minimum run do not stop the pump."
    },
    HOT_WATER_BOOST: {
      defaultState: "Inactive",
      oneShot: true,
      description: "One-shot hot water boost. Requests the configured target (default 65 °C) from the boiler, then switches off and disables itself when that temperature is reached.",
      activation: "Immediately when enabled — the boiler is requested at the configured target.",
      reset: "Top temperature ≥ target → boiler OFF and the rule disables itself. Disabling the rule also sends boiler OFF.",
      notes: "One-shot: after completion the rule stays armed but inactive (state Completed). Untick then tick the checkbox to run it again; unticking disarms it. Set the target with the gear icon."
    },
    LEGIONELLA: {
      defaultState: "Inactive",
      oneShot: true,
      description: "Anti-legionella thermal disinfection. Heats the tank to 75 °C, confirms at least 70 °C, holds that temperature for 15 minutes, then finishes and switches off.",
      activation: "Immediately when enabled — the boiler is requested at 75 °C.",
      reset: "Top ≥ 70 °C starts the 15-minute hold; after the hold, boiler OFF and self-disable. If top drops to ≤ 65 °C during the hold, warm-up restarts.",
      fixedConfig: "Fixed warm-up 75 °C, hold ≥ 70 °C for 15 min. No configurable parameters.",
      notes: "One-shot: after completion the rule stays armed but inactive (state Completed). Untick then tick the checkbox to run it again; unticking disarms it."
    },
    LOW_TEMPERATURE_BOOST: {
      defaultState: "Active",
      description: "Low-temperature boost. Raises the boiler to 35 °C when the tank top drops too low, then cancels when it recovers.",
      activation: "Top temperature ≤ configured trigger → request 35 °C.",
      reset: "Top temperature ≥ configured target → boiler OFF."
    },
    HEAT_PUMP_CONTROL: {
      defaultState: "Active",
      description: "Heat-pump relay aggregator. Collects ON/OFF requests from every rule and runs the relay while at least one request is active.",
      activation: "Any rule sends relay ON; its requester ID is added.",
      reset: "The last requester sends relay OFF → relay OFF. Sensor errors clear all requests and disable the rule.",
      fixedConfig: "No configurable parameters. Request list is managed by the other rules.",
      notes: "Turning this rule off stops all hardware heat-pump control, even if other rules still request the pump."
    },
    BOILER_CONTROL: {
      defaultState: "Active",
      description: "Boiler output aggregator. Collects temperature requests from all rules, drives the boiler to the highest requested setpoint (ramped at 0.2 °C/s), and enforces safety timeouts.",
      activation: "Any rule sends a boiler setpoint request; the highest target wins. The boiler idles at 90 °C (OFF) when no request is active.",
      reset: "All requests released → 90 °C idle. A configured sensor timeout or efficiency fault stops the output. Disabling sends idle.",
      notes: "The aggregator must stay enabled for any rule to control the boiler hardware."
    }
  };

  // Mirrors the adapter's RuleStateValue (WATER_TANK_RULE_STATE). It explains
  // why a rule is (not) running: disabled by policy, idle, running, finished, or
  // stopped by a safety trip.
  const RULE_STATE_META = {
    RUNNING: { label: "Running", badge: "badge--on" },
    IDLE: { label: "Idle", badge: "badge--neutral" },
    COMPLETED: { label: "Completed", badge: "badge--neutral" },
    TRIPPED: { label: "Tripped", badge: "badge--warning" },
    DISABLED: { label: "Disabled", badge: "badge--off" },
    UNKNOWN: { label: "Unknown", badge: "badge--neutral" }
  };

  const RULE_CONFIG = {
    MIN_TEMPERATURE: [
      { label: "Trigger", path: ["minTemp", "trigger"], unit: "°C", register: 200 },
      { label: "Target", path: ["minTemp", "target"], unit: "°C", register: 201 }
    ],
    HIGH_PRODUCTION_YIELD: [
      { label: "Max tank temp", path: ["highProd", "maxTankTemp"], unit: "°C", register: 208 },
      { label: "Min run time", path: ["highProd", "minRunTime"], unit: "min", register: 209 },
      { label: "Confirmation time", path: ["highProd", "confirmationTime"], unit: "min", register: 210 },
      { label: "Watchdog timeout", path: ["highProd", "watchdogTimeout"], unit: "min", register: 211 },
      { label: "PV threshold", path: ["highProd", "pvThreshold"], unit: "W", register: 212 },
      { label: "Import limit", path: ["highProd", "importLimit"], unit: "W", register: 213 }
    ],
    HOT_WATER_BOOST: [
      { label: "Target", path: ["hotWaterBoost", "target"], unit: "°C", register: 216 }
    ],
    LOW_TEMPERATURE_BOOST: [
      { label: "Trigger", path: ["lowTempBoost", "trigger"], unit: "°C", register: 232 },
      { label: "Target", path: ["lowTempBoost", "target"], unit: "°C", register: 233 }
    ],
    BOILER_CONTROL: [
      { label: "Sensor timeout", path: ["boiler", "sensorTimeoutMin"], unit: "min", register: 320 },
      { label: "Efficiency timeout", path: ["boiler", "efficiencyTimeoutMin"], unit: "min", register: 321 }
    ]
  };

  const state = {
    status: null,
    statusMeta: null,
    rules: null,
    rulesMeta: null,
    config: null,
    configMeta: null,
    energy: null,
    energyHistory: [],
    energyHistoryCapacity: ENERGY_HISTORY_LIMIT,
    schedules: null,
    schedulesDir: "",
    schedulesLoadedAt: null,
    firmware: null,
    firmwareLatest: "",
    firmwareLoadedAt: null,
    firmwareDevice: null,
    firmwareUpdateAvailable: false,
    scheduleForm: { mode: "create", id: null },
    configGroup: STANDALONE_CONFIG_GROUPS[0].key,
    expandedRules: {},
    debug: { pending: false },
    lastUpdateAt: null,
    pending: {
      reset: false,
      rules: {},
      config: {},
      schedule: {},
      scheduleSave: false,
      firmware: {},
      firmwareUpload: false
    },
    connection: "waiting",
    toastTimer: null
  };
function getJSON(path) {
    return $.ajax({
      url: API + path,
      method: "GET",
      dataType: "json",
      cache: false
    });
  }

  function writeJSON(method, path, body) {
    return $.ajax({
      url: API + path,
      method: method,
      contentType: "application/json",
      data: JSON.stringify(body),
      cache: false
    });
  }

  function clamp(value, min, max) {
    return Math.min(max, Math.max(min, value));
  }

  function finiteNumber(value) {
    return typeof value === "number" && Number.isFinite(value);
  }

  function formatTemperature(value) {
    return finiteNumber(value) ? value.toFixed(1) + "°C" : "—";
  }

  function formatWatts(value) {
    if (!finiteNumber(value)) return "—";
    return new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 }).format(value);
  }

  function formatAge(seconds) {
    if (!finiteNumber(seconds) || seconds < 0) return "—";
    if (seconds < 60) return Math.round(seconds) + "s";
    if (seconds < 3600) {
      const minutes = Math.floor(seconds / 60);
      const remainder = Math.floor(seconds % 60);
      return minutes + "m " + String(remainder).padStart(2, "0") + "s";
    }
    const hours = Math.floor(seconds / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    return hours + "h " + String(minutes).padStart(2, "0") + "m";
  }

  function ageSeconds(meta) {
    if (!meta || !meta.updatedAt) return null;
    const updatedAt = new Date(meta.updatedAt).getTime();
    if (Number.isNaN(updatedAt)) return null;
    return Math.max(0, (Date.now() - updatedAt) / 1000);
  }

  function formatTime(value) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return new Intl.DateTimeFormat("en-GB", {
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit"
    }).format(date);
  }

  function getPath(source, path) {
    return path.reduce((current, key) => (current == null ? undefined : current[key]), source);
  }

  function setPath(target, path, value) {
    const last = path.length - 1;
    path.forEach((key, index) => {
      if (index === last) {
        target[key] = value;
        return;
      }
      if (target[key] == null || typeof target[key] !== "object") target[key] = {};
      target = target[key];
    });
  }

  function parseJSON(text) {
    if (!text) return null;
    try { return JSON.parse(text); } catch (error) { return null; }
  }

  function problemMessage(xhr, fallback) {
    const problem = xhr.responseJSON || parseJSON(xhr.responseText);
    if (problem && (problem.title || problem.detail || problem.errors)) {
      let message = problem.title || "Request failed";
      if (problem.detail) message += ": " + problem.detail;
      if (Array.isArray(problem.errors) && problem.errors.length) {
        message += " (" + problem.errors.map((item) => item.field + ": " + item.message).join("; ") + ")";
      }
      return message;
    }
    if (xhr.status === 0) return "Cannot reach GoWater. Check the network connection.";
    return fallback + (xhr.status ? " (HTTP " + xhr.status + ")" : "");
  }

  function showAlert(message) {
    $("#alert-banner").text(message).prop("hidden", false);
  }

  function clearAlert() {
    $("#alert-banner").text("").prop("hidden", true);
  }

  function toast(message, isError) {
    const $toast = $("#toast");
    window.clearTimeout(state.toastTimer);
    $toast.text(message)
      .toggleClass("toast--error", Boolean(isError))
      .prop("hidden", false);
    state.toastTimer = window.setTimeout(() => $toast.prop("hidden", true), isError ? 6000 : 3200);
  }

  function setConnection(kind, label) {
    state.connection = kind;
    const $pill = $("#connection-state");
    $pill.removeClass("status-pill--online status-pill--offline status-pill--waiting")
      .addClass("status-pill--" + kind)
      .text(label);
    $(".app-shell")
      .toggleClass("is-offline", kind === "offline")
      .attr("data-connection", kind);
    renderFreshnessBadges();
    renderMetaAges();
  }

  function markOnline() {
    setConnection("online", "Online");
    clearAlert();
  }

  function markWaiting() {
    setConnection("waiting", "Waiting for data");
  }

  function markOffline() {
    setConnection("offline", "Offline");
  }

  function freshnessClass(value) {
    return ["fresh", "delayed", "old", "offline"].includes(value) ? value : "unknown";
  }

  function setFreshness($target, meta) {
    const freshness = state.connection === "offline"
      ? "offline"
      : (meta && meta.freshness ? meta.freshness : "unknown");
    $target.removeClass("freshness--fresh freshness--delayed freshness--old freshness--offline freshness--unknown")
      .addClass("freshness--" + freshnessClass(freshness))
      .text(freshness);
  }

  function renderFreshnessBadges() {
    setFreshness($("#status-freshness"), state.status && state.status.meta ? state.status.meta : null);
    setFreshness($("#config-freshness"), state.configMeta);
  }

  function metaText(label, meta) {
    const offline = state.connection === "offline";
    const age = ageSeconds(meta);
    if (age == null) return label + ": " + (offline ? "offline · no data" : "waiting for data.");
    return label + ": " + (offline ? "offline · " : "") +
      "last update " + formatAge(age) + " ago · " + formatTime(meta.updatedAt);
  }

  // Short stamp shown right under the Rules "x/y enabled" counter.
  function rulesRefreshedText() {
    const meta = state.rulesMeta;
    const age = ageSeconds(meta);
    if (age == null) {
      return state.connection === "offline" ? "rules: offline" : "not refreshed yet";
    }
    return "refreshed " + formatAge(age) + " ago · " + formatTime(meta.updatedAt);
  }

  function noteUpdate(meta) {
    if (!meta || !meta.updatedAt) return;
    const date = new Date(meta.updatedAt);
    if (!Number.isNaN(date.getTime())) state.lastUpdateAt = date;
  }

  function renderLastUpdate() {
    if (!state.lastUpdateAt) {
      $("#last-update").text("No data yet");
      return;
    }
    const seconds = Math.max(0, (Date.now() - state.lastUpdateAt.getTime()) / 1000);
    $("#last-update").text("Updated " + formatAge(seconds) + " ago");
  }

  function renderMetaAges() {
    renderLastUpdate();
    $("#status-meta").text(metaText("Controller", state.status ? state.status.meta : null));
    $("#rules-refreshed").text(rulesRefreshedText());
    $("#config-meta").text(metaText("Configuration", state.configMeta));
    $("#energy-meta").text(metaText("Meter", state.energy ? state.energy.meta : null));
  }
function temperaturePercent(value) {
    return finiteNumber(value) ? clamp((value / MAX_TEMP_C) * 100, 0, 100) : 0;
  }

  function temperatureColor(value, alpha) {
    const opacity = finiteNumber(alpha) ? alpha : 1;
    if (!finiteNumber(value)) return `rgba(56, 189, 248, ${opacity * 0.35})`;

    const position = clamp(value / MAX_TEMP_C, 0, 1);
    let lower = TEMPERATURE_COLOR_STOPS[0];
    let upper = TEMPERATURE_COLOR_STOPS[TEMPERATURE_COLOR_STOPS.length - 1];

    for (let index = 0; index < TEMPERATURE_COLOR_STOPS.length - 1; index += 1) {
      const start = TEMPERATURE_COLOR_STOPS[index];
      const end = TEMPERATURE_COLOR_STOPS[index + 1];
      if (position >= start.at && position <= end.at) {
        lower = start;
        upper = end;
        break;
      }
    }

    const span = upper.at - lower.at || 1;
    const mix = (position - lower.at) / span;
    const rgb = lower.rgb.map((channel, index) => Math.round(channel + (upper.rgb[index] - channel) * mix));
    return `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${opacity})`;
  }

  function renderStatus() {
    const status = state.status;
    if (!status) {
      $("#top-temperature, #bottom-temperature, #top-status, #bottom-status, #status-boiler-setpoint, #status-boiler-output, #status-heatpump, #status-heating-progress").text("—");
      $("#top-bar, #bottom-bar").css("width", "0%");
      $("#tank-fill").css({ height: "0%", background: "", borderTopColor: "" }).removeClass("tank-fill--warm tank-fill--hot");
      $("#tank-top-marker, #tank-bottom-marker").css({ bottom: "0%", borderColor: "" }).find("span").text("—");
      $("#tank-top-dot, #tank-bottom-dot").css({ background: "", color: "" });
      $("#tank-top-legend").text("Top —");
      $("#tank-bottom-legend").text("Bottom —");
      setFreshness($("#status-freshness"), null);
      $("#status-meta").text(metaText("Controller", null));
      $("#status-boiler-setpoint-hint, #status-boiler-hint, #status-heatpump-hint, #status-heating-progress-hint").text("—");
      return;
    }

    const top = status.top || {};
    const bottom = status.bottom || {};
    const boiler = status.boiler || {};
    const heatPump = status.heatPump || {};

    $("#top-temperature").text(formatTemperature(top.temperature));
    $("#bottom-temperature").text(formatTemperature(bottom.temperature));
    $("#top-status").text(top.status || "unknown");
    $("#bottom-status").text(bottom.status || "unknown");
    $("#top-bar").css("width", temperaturePercent(top.temperature) + "%");
    $("#bottom-bar").css("width", temperaturePercent(bottom.temperature) + "%");

    const topPercent = temperaturePercent(top.temperature);
    const bottomPercent = temperaturePercent(bottom.temperature);
    const topColor = temperatureColor(top.temperature, 0.92);
    const bottomColor = temperatureColor(bottom.temperature, 0.82);
    const fillPercent = Math.max(topPercent, bottomPercent);

    $("#tank-fill")
      .css({
        height: fillPercent + "%",
        background: `linear-gradient(to top, ${bottomColor} 0%, ${topColor} 100%)`,
        borderTopColor: topColor
      })
      .removeClass("tank-fill--warm tank-fill--hot");
    $("#tank-top-marker")
      .css({ bottom: topPercent + "%", borderColor: topColor })
      .find("span")
      .text(formatTemperature(top.temperature));
    $("#tank-bottom-marker")
      .css({ bottom: bottomPercent + "%", borderColor: bottomColor })
      .find("span")
      .text(formatTemperature(bottom.temperature));
    $("#tank-top-dot").css({ background: temperatureColor(top.temperature, 1), color: temperatureColor(top.temperature, 1) });
    $("#tank-bottom-dot").css({ background: temperatureColor(bottom.temperature, 1), color: temperatureColor(bottom.temperature, 1) });
    $("#tank-top-legend").text("Top " + formatTemperature(top.temperature));
    $("#tank-bottom-legend").text("Bottom " + formatTemperature(bottom.temperature));

    const setpointIdle = !finiteNumber(boiler.setpoint) || boiler.setpoint >= 89.9;
    $("#status-boiler-setpoint").text(setpointIdle ? "NO REQ" : formatTemperature(boiler.setpoint));
    $("#status-boiler-setpoint-hint").text(setpointIdle ? "No active boiler request" : "Aggregated request from the rules");
    const boilerIdle = !finiteNumber(boiler.givenToBoiler) || boiler.givenToBoiler >= 89.9;
    $("#status-boiler-output").text(boilerIdle ? "OFF" : formatTemperature(boiler.givenToBoiler));
    $("#status-boiler-hint").text(boilerIdle ? "Gas boiler is at idle" : "Live NTC temperature to the boiler");
    const relayOn = Boolean(heatPump.relayOn);
    const requests = finiteNumber(heatPump.requestCount) ? heatPump.requestCount : 0;
    const requestLabel = requests + " request" + (requests === 1 ? "" : "s");
    $("#status-heatpump").text(relayOn ? "ON" : "OFF");
    $("#status-heatpump-hint").text((relayOn ? "Relay closed" : "Relay open") + " · " + requestLabel);
    const progress = finiteNumber(status.heatingProgress) ? status.heatingProgress : null;
    $("#status-heating-progress").text(progress == null || progress < 0 ? "—" : progress + "%");
    $("#status-heating-progress-hint").text(
      progress == null ? "Unknown" : (progress < 0 ? "Last cycle ended in a safety stop" : "Towards the boiler target")
    );

    setFreshness($("#status-freshness"), status.meta);
    $("#status-meta").text(metaText("Controller", status.meta));
    noteUpdate(status.meta);
  }

  function renderEnergy() {
    const energy = state.energy;
    if (!energy) {
      $("#energy-watts").text("—").removeClass("is-neutral");
      $("#energy-direction").text("idle").removeClass("badge--import badge--export badge--neutral").addClass("badge--neutral");
      renderEnergyGauge(0);
      $("#energy-meta").text(metaText("Meter", null));
      return;
    }

    const watts = finiteNumber(energy.watts) ? energy.watts : 0;
    const exportEnergy = watts < 0;
    const idle = watts === 0;
    $("#energy-watts").text(formatWatts(watts)).toggleClass("is-neutral", idle);
    $("#energy-direction")
      .text(idle ? "idle" : (exportEnergy ? "export" : "import"))
      .removeClass("badge--import badge--export badge--neutral")
      .addClass(idle ? "badge--neutral" : (exportEnergy ? "badge--export" : "badge--import"));
    renderEnergyGauge(watts);
    $("#energy-meta").text(metaText("Meter", energy.meta));
    mergeEnergySample(watts, energy.meta);
    noteUpdate(energy.meta);
  }

  // Gauge geometry: the bar always starts at the left edge and its END marks the
  // balance on a linear scale — left edge = -ENERGY_EXPORT_MAX_W, centre = 0 W
  // (the blue neutral marker), right edge = +ENERGY_IMPORT_MAX_W. Import makes the
  // bar longer, production makes it shorter. The part up to the neutral centre is
  // green, the import overhang fades into red.
  function renderEnergyGauge(watts) {
    const $bar = $("#energy-bar");
    const $gauge = $("#energy-gauge");
    const value = finiteNumber(watts) ? watts : 0;

    if (value === 0) {
      $bar.removeClass("is-import is-export").addClass("is-idle").css({ width: "50%", background: "var(--green)" });
      $gauge.attr("title", "0 W — neutral");
      $gauge.attr("aria-label", "Energy balance 0 W: neutral.");
      return;
    }

    const exporting = value < 0;
    const magnitude = Math.abs(value);
    const widthPercent = exporting
      ? clamp(50 - (magnitude / ENERGY_EXPORT_MAX_W) * 50, 0, 50)
      : clamp(50 + (magnitude / ENERGY_IMPORT_MAX_W) * 50, 50, 100);

    if (exporting) {
      $bar.removeClass("is-import is-idle").addClass("is-export").css({ width: widthPercent + "%", background: "var(--green)" });
    } else {
      // The neutral centre sits at 50 % of the track, i.e. at zeroStop % of the bar.
      const zeroStop = (50 / widthPercent) * 100;
      $bar.removeClass("is-export is-idle").addClass("is-import").css({
        width: widthPercent + "%",
        background:
          "linear-gradient(90deg, var(--green) 0%, var(--green) " + zeroStop.toFixed(2) + "%, var(--red) 100%)"
      });
    }

    const limit = exporting ? ENERGY_EXPORT_MAX_W : ENERGY_IMPORT_MAX_W;
    const label =
      (exporting ? "Production " : "Import ") +
      formatWatts(magnitude) +
      " W of " +
      formatWatts(limit) +
      " W" +
      (magnitude >= limit ? " (gauge limit)" : "");
    $gauge.attr("title", label);
    $gauge.attr("aria-label", "Energy balance " + label + ".");
  }

  let energyChartGeometry = null;
  let energyChartHover = null;

  function formatClock(value) {
    const date = value instanceof Date ? value : new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" }).format(date);
  }

  // Accepts the /energy/history payload and returns ascending samples (time in ms).
  function normalizeEnergyHistory(points, capacity) {
    const samples = [];
    (Array.isArray(points) ? points : []).forEach((point) => {
      const at = point && point.at ? new Date(point.at).getTime() : NaN;
      if (Number.isNaN(at) || !finiteNumber(point.watts)) return;
      samples.push({ at: at, watts: point.watts });
    });
    samples.sort((left, right) => left.at - right.at);
    const limit = finiteNumber(capacity) && capacity > 0 ? Math.floor(capacity) : ENERGY_HISTORY_LIMIT;
    return samples.slice(-limit);
  }

  // The live /energy/current poll appends its own point, so the chart follows the
  // meter without waiting for the slower history poll; the next history response
  // replaces the whole series with the server-side truth.
  function mergeEnergySample(watts, meta) {
    if (!finiteNumber(watts) || !meta || !meta.updatedAt) return;
    const at = new Date(meta.updatedAt).getTime();
    if (Number.isNaN(at)) return;

    const history = state.energyHistory;
    const newest = history.length ? history[history.length - 1] : null;
    if (newest && newest.at >= at) return;

    history.push({ at: at, watts: watts });
    const limit = state.energyHistoryCapacity || ENERGY_HISTORY_LIMIT;
    while (history.length > limit) history.shift();
    renderEnergyChart();
  }

  function energyHistoryRangeText(samples) {
    if (!samples.length) return "—";
    const first = samples[0].at;
    const last = samples[samples.length - 1].at;
    return formatClock(first) + " → " + formatClock(last) + " · " + formatAge(Math.max(0, (last - first) / 1000));
  }

  function renderEnergyChart() {
    const samples = state.energyHistory;
    $("#energy-history-empty").prop("hidden", samples.length > 0);
    $("#energy-history-count").text(samples.length + " / " + (state.energyHistoryCapacity || ENERGY_HISTORY_LIMIT) + " points");
    $("#energy-history-range").text(energyHistoryRangeText(samples));
    drawEnergyChart(samples);
  }

  function energyChartColor(watts) {
    return watts < 0 ? ENERGY_CHART_COLORS.export : ENERGY_CHART_COLORS.import;
  }

  function drawEnergyChart(samples) {
    const canvas = document.getElementById("energy-chart");
    if (!canvas || !canvas.getContext) return;

    const ratio = window.devicePixelRatio || 1;
    const rect = canvas.getBoundingClientRect();
    const width = Math.max(180, Math.round(rect.width || canvas.clientWidth || 320));
    const height = Math.max(140, Math.round(rect.height || canvas.clientHeight || 200));
    if (canvas.width !== Math.round(width * ratio) || canvas.height !== Math.round(height * ratio)) {
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
    }

    const ctx = canvas.getContext("2d");
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.clearRect(0, 0, width, height);

    const left = ENERGY_CHART_PAD.left;
    const right = Math.max(left + 1, width - ENERGY_CHART_PAD.right);
    const top = ENERGY_CHART_PAD.top;
    const bottom = Math.max(top + 1, height - ENERGY_CHART_PAD.bottom);
    const plotWidth = right - left;
    const plotHeight = bottom - top;

    // Y axis: production is negative (below zero), import is positive (above).
    // Zero always stays inside the range, so the sign keeps its meaning.
    let minWatts = 0;
    let maxWatts = 0;
    samples.forEach((sample) => {
      minWatts = Math.min(minWatts, sample.watts);
      maxWatts = Math.max(maxWatts, sample.watts);
    });
    let span = maxWatts - minWatts;
    if (span < ENERGY_CHART_MIN_SPAN_W) {
      const grow = (ENERGY_CHART_MIN_SPAN_W - span) / 2;
      minWatts -= grow;
      maxWatts += grow;
      span = maxWatts - minWatts;
    }
    const pad = span * 0.12;
    minWatts -= pad;
    maxWatts += pad;
    span = maxWatts - minWatts;

    const yOf = (watts) => bottom - ((watts - minWatts) / span) * plotHeight;

    // X axis: the sample timestamps themselves, so real gaps stay visible.
    const firstAt = samples.length ? samples[0].at : Date.now();
    const lastAt = samples.length ? samples[samples.length - 1].at : firstAt;
    const timeSpan = lastAt - firstAt;
    const xOf = (at) => (timeSpan <= 0 ? left + plotWidth / 2 : left + ((at - firstAt) / timeSpan) * plotWidth);

    energyChartGeometry = { samples: samples, xOf: xOf, yOf: yOf };

    ctx.font = "11px 'Segoe UI', system-ui, sans-serif";
    ctx.lineWidth = 1;

    // Horizontal grid + watt labels.
    const steps = 4;
    ctx.textAlign = "right";
    ctx.textBaseline = "middle";
    for (let index = 0; index <= steps; index += 1) {
      const watts = maxWatts - (span * index) / steps;
      const y = yOf(watts);
      ctx.strokeStyle = ENERGY_CHART_COLORS.grid;
      ctx.beginPath();
      ctx.moveTo(left, Math.round(y) + 0.5);
      ctx.lineTo(right, Math.round(y) + 0.5);
      ctx.stroke();
      ctx.fillStyle = ENERGY_CHART_COLORS.label;
      ctx.fillText(formatWatts(Math.round(watts)), left - 8, y);
    }

    const zeroY = yOf(0);
    ctx.save();
    ctx.strokeStyle = ENERGY_CHART_COLORS.zero;
    ctx.setLineDash([4, 4]);
    ctx.beginPath();
    ctx.moveTo(left, Math.round(zeroY) + 0.5);
    ctx.lineTo(right, Math.round(zeroY) + 0.5);
    ctx.stroke();
    ctx.restore();

    // Time labels under the plot.
    ctx.textAlign = "center";
    ctx.textBaseline = "top";
    ctx.fillStyle = ENERGY_CHART_COLORS.label;
    if (samples.length) {
      const labels = Math.min(4, samples.length);
      for (let index = 0; index < labels; index += 1) {
        const at = labels === 1 ? firstAt : firstAt + (timeSpan * index) / (labels - 1);
        ctx.fillText(formatClock(at), clamp(xOf(at), left + 16, right - 16), bottom + 6);
      }
    }

    // Series: area to the zero line plus the line itself, coloured by sign.
    if (samples.length === 1) {
      const point = samples[0];
      ctx.fillStyle = energyChartColor(point.watts).line;
      ctx.beginPath();
      ctx.arc(xOf(point.at), yOf(point.watts), 3.5, 0, Math.PI * 2);
      ctx.fill();
    } else if (samples.length > 1) {
      ctx.lineJoin = "round";
      ctx.lineWidth = 1.6;
      for (let index = 1; index < samples.length; index += 1) {
        const previous = samples[index - 1];
        const current = samples[index];
        const x0 = xOf(previous.at);
        const x1 = xOf(current.at);
        const y0 = yOf(previous.watts);
        const y1 = yOf(current.watts);
        const color = energyChartColor(previous.watts + current.watts);

        ctx.fillStyle = color.fill;
        ctx.beginPath();
        ctx.moveTo(x0, zeroY);
        ctx.lineTo(x0, y0);
        ctx.lineTo(x1, y1);
        ctx.lineTo(x1, zeroY);
        ctx.closePath();
        ctx.fill();

        ctx.strokeStyle = color.line;
        ctx.beginPath();
        ctx.moveTo(x0, y0);
        ctx.lineTo(x1, y1);
        ctx.stroke();
      }

      const newest = samples[samples.length - 1];
      ctx.fillStyle = energyChartColor(newest.watts).line;
      ctx.beginPath();
      ctx.arc(xOf(newest.at), yOf(newest.watts), 3, 0, Math.PI * 2);
      ctx.fill();
    }

    if (energyChartHover != null && samples[energyChartHover]) {
      const sample = samples[energyChartHover];
      const x = xOf(sample.at);
      const y = yOf(sample.watts);
      ctx.save();
      ctx.strokeStyle = ENERGY_CHART_COLORS.hover;
      ctx.setLineDash([3, 3]);
      ctx.beginPath();
      ctx.moveTo(x, top);
      ctx.lineTo(x, bottom);
      ctx.stroke();
      ctx.restore();
      ctx.fillStyle = energyChartColor(sample.watts).line;
      ctx.beginPath();
      ctx.arc(x, y, 4, 0, Math.PI * 2);
      ctx.fill();
      showEnergyChartTooltip(sample, x, y);
    } else {
      $("#energy-chart-tooltip").prop("hidden", true);
    }
  }

  function showEnergyChartTooltip(sample, x, y) {
    const $tooltip = $("#energy-chart-tooltip");
    if (!$tooltip.length) return;

    const direction = sample.watts < 0 ? "export" : (sample.watts > 0 ? "import" : "idle");
    $tooltip
      .empty()
      .append($("<strong>").text(formatWatts(sample.watts) + " W"))
      .append($("<span>").text(formatClock(sample.at) + " · " + direction))
      .prop("hidden", false);

    const wrapper = $tooltip.parent().get(0);
    const bounds = wrapper ? wrapper.getBoundingClientRect().width : 0;
    const tipWidth = $tooltip.outerWidth() || 0;
    $tooltip.css({
      left: clamp(x - tipWidth / 2, 0, Math.max(0, bounds - tipWidth)) + "px",
      top: Math.max(0, y - 54) + "px"
    });
  }

  function bindEnergyChartHandlers() {
    const canvas = document.getElementById("energy-chart");
    if (!canvas) return;

    $(canvas).on("mousemove", (event) => {
      const geometry = energyChartGeometry;
      if (!geometry || !geometry.samples.length) return;

      const offsetX = event.clientX - canvas.getBoundingClientRect().left;
      let nearest = 0;
      let best = Infinity;
      geometry.samples.forEach((sample, index) => {
        const distance = Math.abs(geometry.xOf(sample.at) - offsetX);
        if (distance < best) {
          best = distance;
          nearest = index;
        }
      });

      if (nearest === energyChartHover) return;
      energyChartHover = nearest;
      drawEnergyChart(state.energyHistory);
    });

    $(canvas).on("mouseleave", () => {
      if (energyChartHover == null) return;
      energyChartHover = null;
      drawEnergyChart(state.energyHistory);
    });

    let resizeTimer = null;
    $(window).on("resize", () => {
      if (resizeTimer) window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(() => drawEnergyChart(state.energyHistory), 140);
    });
  }

  let activeRuleTooltip = null;

  function ruleInfo(rule) {
    const key = String(rule.name || "").toUpperCase();
    return RULE_INFO[key] || {
      defaultState: "Unknown",
      description: "No description is available for this rule.",
      activation: "—",
      reset: "—"
    };
  }

  function isOneShotRule(rule) {
    return Boolean(ruleInfo(rule).oneShot);
  }

  function ruleStateMeta(rule) {
    const state = String(rule.state || "").toUpperCase();
    if (RULE_STATE_META[state]) return RULE_STATE_META[state];
    // Fallback for payloads without a lifecycle state.
    return rule.isActive
      ? { label: "Active", badge: "badge--on" }
      : { label: "Inactive", badge: "badge--off" };
  }

  // Returns the configuration groups owned by a rule (usually exactly one).
  function configGroupsFor(rule) {
    const name = String(rule.name || "").toUpperCase();
    return CONFIG_GROUPS.filter((group) => group.rule && group.rule.toUpperCase() === name);
  }

  function appendTooltipSection($tooltip, title, text) {
    if (!text) return;
    const $section = $("<div>").addClass("tooltip-section");
    $("<strong>").text(title).appendTo($section);
    $("<p>").text(text).appendTo($section);
    $section.appendTo($tooltip);
  }

  function appendTooltipConfig($tooltip, rule, info) {
    const items = RULE_CONFIG[String(rule.name || "").toUpperCase()] || [];
    if (!items.length) {
      if (!info.fixedConfig) return;
      const $fixed = $("<div>").addClass("tooltip-section");
      $("<strong>").text("Configuration").appendTo($fixed);
      $("<p>").text(info.fixedConfig).appendTo($fixed);
      $fixed.appendTo($tooltip);
      return;
    }

    const $section = $("<div>").addClass("tooltip-section");
    $("<strong>").text("Current configuration").appendTo($section);
    if (!state.config) {
      $("<p>").text("Configuration has not been loaded yet.").appendTo($section);
      $section.appendTo($tooltip);
      return;
    }

    items.forEach((item) => {
      const value = getPath(state.config, item.path);
      const display = finiteNumber(value) ? value + " " + item.unit : "not loaded";
      const $row = $("<div>").addClass("tooltip-config-row");
      $("<span>").text(item.label + " (reg " + item.register + ")").appendTo($row);
      $("<strong>").text(display).appendTo($row);
      $row.appendTo($section);
    });
    $section.appendTo($tooltip);
  }

  const CRON_FIELD_LEGEND = "minute 0-59 · hour 0-23 · day 1-31 · month 1-12 · weekday 0-6 (0 = Sunday)";
  const CRON_EXAMPLES = [
    { expr: "0 18 * * *", text: "Every day at 18:00" },
    { expr: "0 0 15 10 *", text: "15 October at 00:00 — every year (season start)" },
    { expr: "0 0 15 3 *", text: "15 March at 00:00 — every year (season end)" },
    { expr: "30 6 * * 1", text: "Every Monday at 06:30" }
  ];

  // Places a tooltip under its anchor, flipping above when there is no room.
  function positionTooltip($tooltip, $anchor) {
    const anchorElement = $anchor && $anchor[0];
    const tooltipElement = $tooltip && $tooltip[0];
    if (!anchorElement || !tooltipElement) return;

    const anchorRect = anchorElement.getBoundingClientRect();
    const tooltipRect = tooltipElement.getBoundingClientRect();
    const margin = 12;
    let left = anchorRect.left + anchorRect.width / 2 - tooltipRect.width / 2;
    left = clamp(left, margin, Math.max(margin, window.innerWidth - tooltipRect.width - margin));
    let top = anchorRect.bottom + 8;
    if (top + tooltipRect.height > window.innerHeight - margin) {
      top = anchorRect.top - tooltipRect.height - 8;
    }
    top = clamp(top, margin, Math.max(margin, window.innerHeight - tooltipRect.height - margin));

    $tooltip.css({ left: left + "px", top: top + "px", visibility: "visible" });
  }

  function showRuleTooltip(rule, $anchor) {
    const info = ruleInfo(rule);
    const $tooltip = $("#rule-tooltip").empty();

    $("<h4>").text(rule.name).appendTo($tooltip);
    $("<div>").addClass("tooltip-meta")
      .text("Default state: " + info.defaultState + " · id " + rule.id)
      .appendTo($tooltip);
    $("<p>").text(info.description).appendTo($tooltip);
    appendTooltipSection($tooltip, "Activation", info.activation);
    appendTooltipSection($tooltip, "Stops / resets", info.reset);
    appendTooltipConfig($tooltip, rule, info);
    if (info.notes) {
      $("<div>").addClass("tooltip-note").text(info.notes).appendTo($tooltip);
    }

    $tooltip.prop("hidden", false).css({ visibility: "hidden", left: "0px", top: "0px" });
    positionTooltip($tooltip, $anchor);
    if (activeRuleTooltip) activeRuleTooltip.attr("aria-expanded", "false");
    activeRuleTooltip = $anchor;
    $anchor.attr("aria-expanded", "true");
  }

  function hideRuleTooltip() {
    if (activeRuleTooltip) {
      activeRuleTooltip.attr("aria-expanded", "false");
      activeRuleTooltip = null;
    }
    $("#rule-tooltip").prop("hidden", true).empty();
  }

  // Help popover for the cron expression field: field legend + worked examples.
  let activeCronTooltip = null;

  function showCronTooltip($anchor) {
    const $tooltip = $("#schedule-tooltip").empty();

    $("<h4>").text("Cron expression").appendTo($tooltip);
    $("<div>").addClass("tooltip-meta")
      .text("Five fields: minute hour day-of-month month day-of-week")
      .appendTo($tooltip);

    appendTooltipSection($tooltip, "Ranges", CRON_FIELD_LEGEND);

    const $section = $("<div>").addClass("tooltip-section");
    $("<strong>").text("Examples").appendTo($section);
    CRON_EXAMPLES.forEach((example) => {
      const $row = $("<div>").addClass("tooltip-config-row");
      $("<span>").text(example.text).appendTo($row);
      $("<strong>").text(example.expr).appendTo($row);
      $row.appendTo($section);
    });
    $section.appendTo($tooltip);

    $("<div>").addClass("tooltip-note")
      .text("Shortcuts @hourly, @daily and @midnight also work. When both day fields are set, either one may match.")
      .appendTo($tooltip);

    $tooltip.prop("hidden", false).css({ visibility: "hidden", left: "0px", top: "0px" });
    positionTooltip($tooltip, $anchor);
    if (activeCronTooltip) activeCronTooltip.attr("aria-expanded", "false");
    activeCronTooltip = $anchor;
    $anchor.attr("aria-expanded", "true");
  }

  function hideCronTooltip() {
    if (activeCronTooltip) {
      activeCronTooltip.attr("aria-expanded", "false");
      activeCronTooltip = null;
    }
    $("#schedule-tooltip").prop("hidden", true).empty();
  }

  function attachRuleInfoHandlers(rule, $button) {
    $button
      .on("mouseenter.ruleTooltip focus.ruleTooltip", () => showRuleTooltip(rule, $button))
      .on("mouseleave.ruleTooltip blur.ruleTooltip", hideRuleTooltip)
      .on("click.ruleTooltip", (event) => {
        event.preventDefault();
        event.stopPropagation();
        showRuleTooltip(rule, $button);
      });
  }

  function bindRuleTooltipHandlers() {
    $(document)
      .off(".ruleTooltip")
      .on("click.ruleTooltip", (event) => {
        if (!$(event.target).closest(".rule-info, #rule-tooltip").length) hideRuleTooltip();
      })
      .on("keydown.ruleTooltip", (event) => {
        if (event.key === "Escape") hideRuleTooltip();
      });
    $(window).off(".ruleTooltip").on("scroll.ruleTooltip resize.ruleTooltip", hideRuleTooltip);

    $(document)
      .off(".scheduleHelp")
      .on("click.scheduleHelp", (event) => {
        if (!$(event.target).closest("#cron-help, #schedule-tooltip").length) hideCronTooltip();
      })
      .on("keydown.scheduleHelp", (event) => {
        if (event.key === "Escape") hideCronTooltip();
      });
    $(window).off(".scheduleHelp").on("scroll.scheduleHelp resize.scheduleHelp", hideCronTooltip);
  }

  function renderRules() {
    hideRuleTooltip();
    renderDebugCard();
    const allRules = Array.isArray(state.rules) ? state.rules : [];
    const rules = allRules.filter((rule) => !isDebugRule(rule));
    const $body = $("#rules-body").empty();

    if (!rules.length) {
      $("#rules-empty").prop("hidden", false).text("Waiting for rules from the adapter.");
      $("#rules-count").text("—").removeClass("badge--on badge--off").addClass("badge--neutral");
      $("#rules-refreshed").text(rulesRefreshedText());
      return;
    }

    $("#rules-empty").prop("hidden", true);

    rules.forEach((rule) => {
      const oneShot = isOneShotRule(rule);
      const $row = $("<tr>").attr("data-rule", rule.name);
      const $nameCell = $("<td>");
      const $nameLine = $("<div>").addClass("rule-name-line");
      $("<span>").addClass("rule-name-text").text(rule.name).appendTo($nameLine);
      if (oneShot) {
        $("<span>").addClass("rule-one-shot").text("one-shot").appendTo($nameLine);
      }

      const $info = $("<button>", {
        type: "button",
        class: "rule-info",
        "aria-label": "About " + rule.name,
        "aria-expanded": "false",
        "aria-describedby": "rule-tooltip"
      }).text("i");
      attachRuleInfoHandlers(rule, $info);
      $info.appendTo($nameLine);

      const hasConfig = configGroupsFor(rule).length > 0;
      if (hasConfig) {
        const expanded = Boolean(state.expandedRules[rule.name]);
        const $gear = $("<button>", {
          type: "button",
          class: "rule-info rule-gear" + (expanded ? " is-open" : ""),
          "aria-label": "Configure " + rule.name,
          "aria-expanded": expanded ? "true" : "false",
          title: "Show the settings used by " + rule.name
        }).text("\u2699");
        $gear.on("click", (event) => {
          event.preventDefault();
          event.stopPropagation();
          toggleRuleConfig(rule.name);
        });
        $gear.appendTo($nameLine);
      }

      $("<div>").addClass("rule-name")
        .append($nameLine, $("<span>").addClass("rule-id").text("id " + rule.id))
        .appendTo($nameCell);

      const stateMeta = ruleStateMeta(rule);
      const $activeCell = $("<td>").append(
        $("<span>").addClass("badge " + stateMeta.badge).text(stateMeta.label)
      );

      const $toggle = $("<input>", {
        type: "checkbox",
        checked: Boolean(rule.isEnabled),
        disabled: Boolean(state.pending.rules[rule.name]),
        "aria-label": (rule.isEnabled ? "Disable " : "Enable ") + rule.name
      });
      $toggle.on("change", function () { setRule(rule, $(this)); });
      const $enabledCell = $("<td>").append(
        $("<label>").addClass("rule-toggle").append($toggle)
      );

      $row.append($nameCell, $activeCell, $enabledCell).appendTo($body);
      if (hasConfig && state.expandedRules[rule.name]) {
        ruleConfigDetailRow(rule).appendTo($body);
      }
    });

    const enabledCount = rules.filter((rule) => rule.isEnabled).length;
    $("#rules-count")
      .text(enabledCount + "/" + rules.length + " enabled")
      .removeClass("badge--on badge--off badge--neutral")
      .addClass(enabledCount > 0 ? "badge--on" : "badge--neutral");
    $("#rules-refreshed").text(rulesRefreshedText());
    noteUpdate(state.rulesMeta);
  }

  function setRule(rule, $input) {
    sendRuleCommand(rule, $input.prop("checked"), $input);
  }

  // --- Debug override (manual hardware control) ---------------------------

  function isDebugRule(rule) {
    return String(rule && rule.name ? rule.name : "").toUpperCase() === DEBUG_RULE_NAME;
  }

  function debugRuleState() {
    const rules = Array.isArray(state.rules) ? state.rules : [];
    const rule = rules.find(isDebugRule);
    if (!rule) return { present: false, active: false };
    const active = Boolean(rule.isActive) || String(rule.state || "").toUpperCase() === "RUNNING";
    return { present: true, active: active };
  }

  function renderDebugCard() {
    const info = debugRuleState();
    const pending = Boolean(state.debug.pending);

    $("#debug-state")
      .text(info.active ? "active" : "inactive")
      .removeClass("badge--on badge--off badge--neutral")
      .addClass(info.active ? "badge--on" : "badge--neutral");

    $("#debug-meta").text(info.active
      ? "Debug mode active — every other rule is disabled. Release to restore them."
      : "Debug mode is inactive; the automation rules are in control.");

    $("#debug-pot, #debug-relay, #debug-apply, #debug-release").prop("disabled", pending);
  }

  function applyDebug() {
    if (state.debug.pending) return;
    const pot = Number($("#debug-pot").val());
    if (!Number.isInteger(pot) || pot < 0 || pot > 255) {
      toast("Potentiometer step must be a whole number between 0 and 255.", true);
      $("#debug-pot").trigger("focus");
      return;
    }
    const relay = $("#debug-relay").is(":checked");
    if (!window.confirm("Enable debug override? This disables every other rule until you release it.")) return;

    state.debug.pending = true;
    renderDebugCard();
    writeJSON("PUT", "/watertank/debug", { potStep: pot, relay: relay })
      .done(() => {
        toast("Debug override applied.");
        refreshAll(false);
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot apply the debug override"), true))
      .always(() => {
        state.debug.pending = false;
        renderDebugCard();
      });
  }

  function releaseDebug() {
    if (state.debug.pending) return;
    if (!window.confirm("Release the debug override and restore the previous rules?")) return;

    state.debug.pending = true;
    renderDebugCard();
    $.ajax({ url: API + "/watertank/debug", method: "DELETE", cache: false })
      .done(() => {
        toast("Debug override released.");
        refreshAll(false);
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot release the debug override"), true))
      .always(() => {
        state.debug.pending = false;
        renderDebugCard();
      });
  }

  function toggleRuleConfig(name) {
    state.expandedRules[name] = !state.expandedRules[name];
    renderRules();
  }

  // Numeric scaling for a field: the API stores raw units while the form shows a
  // friendlier unit (e.g. SYSTEM sensor offsets are 0.1 °C per count, scale 10).
  function fieldScale(field) {
    return finiteNumber(field.scale) && field.scale > 0 ? field.scale : 1;
  }

  function fieldStep(field) {
    if (finiteNumber(field.step) && field.step > 0) return field.step;
    const scale = fieldScale(field);
    return scale > 1 ? 1 / scale : 1;
  }

  function fieldDecimals(field) {
    return finiteNumber(field.decimals) && field.decimals >= 0 ? field.decimals : 0;
  }

  function fieldDisplay(raw, field) {
    if (!finiteNumber(raw)) return "";
    const scale = fieldScale(field);
    return Number((raw / scale).toFixed(fieldDecimals(field)));
  }

  // One editable field (number input or select, + unit + Save), shared by the
  // Configuration card and the inline rule editor so validation/saving stay in
  // one place.
  function configFieldNode(group, field) {
    const key = group.key + "." + field.param;
    const raw = getPath(state.config, field.path);
    const scale = fieldScale(field);
    let $control;

    if (Array.isArray(field.options)) {
      $control = $("<select>", {
        "data-group": group.key,
        "data-param": field.param,
        "aria-label": group.label + ": " + field.label
      });
      field.options.forEach((option) => {
        $("<option>", { value: option.value }).text(option.label).appendTo($control);
      });
      if (finiteNumber(raw)) $control.val(String(raw));
    } else {
      const attrs = {
        type: "number",
        step: fieldStep(field),
        value: fieldDisplay(raw, field),
        "data-group": group.key,
        "data-param": field.param,
        "aria-label": group.label + ": " + field.label
      };
      if (finiteNumber(field.min)) attrs.min = field.min / scale;
      if (finiteNumber(field.max)) attrs.max = field.max / scale;
      $control = $("<input>", attrs);
    }
    $control.prop("disabled", Boolean(state.pending.config[key]));

    const $button = $("<button>", { type: "button", class: "button" }).text("Save");
    $button.prop("disabled", Boolean(state.pending.config[key]));

    const save = () => saveConfigField(group, field, $control, $button);
    $button.on("click", save);
    $control.on("keydown", (event) => {
      if (event.key === "Enter") {
        event.preventDefault();
        save();
      }
    });

    const $label = $("<label>").append(
      $("<strong>").text(field.label),
      $("<span>").text(field.hint)
    );

    const $row = $("<div>").addClass("config-input-row").append($control);
    if (field.unit) $row.append($("<span>").addClass("config-unit").text(field.unit));
    $row.append($button);

    return $("<div>").addClass("config-field").append($label, $row);
  }

  // The expandable row under a rule, holding its parameters inline.
  function ruleConfigDetailRow(rule) {
    const $cell = $("<td>").attr("colspan", 3);
    const $detail = $("<div>").addClass("rule-detail");
    const groups = configGroupsFor(rule);

    if (!state.config) {
      $detail.append($("<p>").addClass("muted").text("Configuration is not loaded yet. It is fetched automatically — try again in a moment."));
    } else {
      const $fields = $("<div>").addClass("config-fields");
      groups.forEach((group) => {
        group.fields.forEach((field) => configFieldNode(group, field).appendTo($fields));
      });
      $detail.append($fields);
    }

    return $("<tr>").addClass("rule-detail-row").attr("data-rule-detail", rule.name).append($cell.append($detail));
  }

  function sendRuleCommand(rule, enabled, $control) {
    const name = rule.name;
    if (state.pending.rules[name]) return;

    state.pending.rules[name] = true;
    $control.prop("disabled", true);

    writeJSON("PUT", "/watertank/rules/" + encodeURIComponent(name), { enabled: enabled })
      .done(() => {
        toast(name + " " + (enabled ? "enabled" : "disabled") + ".");
        // Refresh the whole dashboard so the state, counters and rule table all
        // reflect the change immediately.
        refreshAll(false);
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot update rule " + name), true);
        renderRules();
      })
      .always(() => {
        state.pending.rules[name] = false;
        if ($control.closest("body").length) $control.prop("disabled", false);
      });
  }

  // --- Schedules (one JSON file per entry) --------------------------------

  function formatDateTime(value) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return new Intl.DateTimeFormat("en-GB", { dateStyle: "short", timeStyle: "short" }).format(date);
  }

  function scheduleTriggerText(schedule) {
    const trigger = (schedule && schedule.trigger) || {};
    if (String(trigger.type).toLowerCase() === "once") {
      return "once · " + formatDateTime(trigger.at);
    }
    const timezone = trigger.timezone ? trigger.timezone : "Europe/Warsaw";
    return "cron · " + (trigger.expr || "—") + " · " + timezone;
  }

  function scheduleActionText(schedule) {
    const action = (schedule && schedule.action) || {};
    return (action.enabled === false ? "disable " : "enable ") + (action.rule || "—");
  }

  // Next activation. A one-shot has none once its instant passed: it either ran
  // (lastRun is set) or expired while GoWater was offline.
  function scheduleNextRunText(schedule) {
    if (!schedule) return "—";
    if (schedule.nextRun) return formatDateTime(schedule.nextRun);
    const once = schedule.trigger && String(schedule.trigger.type).toLowerCase() === "once";
    if (!once) return "—";
    return schedule.lastRun ? "ran " + formatDateTime(schedule.lastRun) : "expired";
  }

  function schedulesMetaText() {
    if (!state.schedulesLoadedAt) return "not loaded yet";
    const count = Array.isArray(state.schedules) ? state.schedules.length : 0;
    return "loaded " + formatTime(state.schedulesLoadedAt) + " · " + count + " file(s)";
  }

  function renderSchedules() {
    const schedules = Array.isArray(state.schedules) ? state.schedules : [];
    const $body = $("#schedules-body").empty();

    $("#schedules-dir").text(state.schedulesDir || "—");
    $("#schedules-meta").text(schedulesMetaText());

    if (!schedules.length) {
      $("#schedules-empty").prop("hidden", false);
      $("#schedules-count").text("—").removeClass("badge--on badge--off").addClass("badge--neutral");
      return;
    }
    $("#schedules-empty").prop("hidden", true);

    schedules.forEach((schedule) => {
      const pending = Boolean(state.pending.schedule[schedule.id]);
      const $row = $("<tr>").attr("data-schedule", schedule.id);

      const $nameLine = $("<div>").addClass("rule-name-line");
      $("<span>").addClass("rule-name-text").text(schedule.name || schedule.id).appendTo($nameLine);
      if (schedule.trigger && String(schedule.trigger.type).toLowerCase() === "once") {
        $("<span>").addClass("rule-one-shot").text("one-shot").appendTo($nameLine);
      }
      const $nameCell = $("<td>").append(
        $("<div>").addClass("rule-name").append(
          $nameLine,
          $("<span>").addClass("rule-id").text(schedule.id),
          $("<span>").addClass("schedule-action").text("→ " + scheduleActionText(schedule))
        )
      );

      const $triggerCell = $("<td>").append(
        $("<span>").addClass("schedule-trigger").text(scheduleTriggerText(schedule))
      );

      const nextText = scheduleNextRunText(schedule);
      const muted = nextText === "—" || nextText === "expired" || nextText.indexOf("ran ") === 0;
      const $nextCell = $("<td>").append(
        $("<span>")
          .addClass("schedule-next" + (muted ? " schedule-next--none" : ""))
          .text(nextText)
      );

      const $edit = $("<button>", { type: "button", class: "button button--small button--ghost" })
        .text("Edit")
        .prop("disabled", pending)
        .on("click", () => openScheduleForm(schedule));
      const $delete = $("<button>", { type: "button", class: "button button--small button--danger" })
        .text("Delete")
        .prop("disabled", pending)
        .on("click", () => deleteSchedule(schedule));
      const $actionsCell = $("<td>").append(
        $("<div>").addClass("schedule-row-actions").append($edit, $delete)
      );

      $row.append($nameCell, $triggerCell, $nextCell, $actionsCell).appendTo($body);
    });

    const oneShotCount = schedules.filter(
      (schedule) => schedule.trigger && String(schedule.trigger.type).toLowerCase() === "once"
    ).length;
    const summary = schedules.length + " schedule" + (schedules.length === 1 ? "" : "s") +
      (oneShotCount ? " · " + oneShotCount + " one-shot" : "");
    $("#schedules-count")
      .text(summary)
      .removeClass("badge--on badge--off badge--neutral")
      .addClass("badge--neutral");
  }

  function toLocalInputValue(value) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    const pad = (part) => String(part).padStart(2, "0");
    return date.getFullYear() + "-" + pad(date.getMonth() + 1) + "-" + pad(date.getDate()) +
      "T" + pad(date.getHours()) + ":" + pad(date.getMinutes());
  }

  // datetime-local inputs carry no timezone, so interpret them as local time and
  // store the absolute instant as RFC3339.
  function fromLocalInputValue(value) {
    if (!value) return "";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return date.toISOString();
  }

  function syncScheduleTriggerFields() {
    const type = String($("#schedule-trigger-type").val());
    $(".schedule-field[data-trigger]").each(function () {
      $(this).prop("hidden", String($(this).data("trigger")) !== type);
    });
    // The help popover belongs to a field that may just have been hidden.
    if (type !== "cron") hideCronTooltip();
  }

  function openScheduleForm(schedule) {
    const editing = Boolean(schedule);
    state.scheduleForm = { mode: editing ? "edit" : "create", id: editing ? schedule.id : null };

    $("#schedule-form-title").text(editing ? "Edit schedule" : "New schedule");
    $("#schedule-id").val(editing ? schedule.id : "").prop("disabled", editing);
    $("#schedule-name").val(editing ? schedule.name || "" : "");

    const trigger = (schedule && schedule.trigger) || {};
    const type = String(trigger.type).toLowerCase() === "once" ? "once" : "cron";
    $("#schedule-trigger-type").val(type);
    $("#schedule-expr").val(trigger.expr || "");
    $("#schedule-timezone").val(trigger.timezone || "Europe/Warsaw");
    $("#schedule-at").val(toLocalInputValue(trigger.at));

    const action = (schedule && schedule.action) || {};
    const rules = Object.keys(RULE_INFO);
    const requested = String(action.rule || "").toUpperCase();
    $("#schedule-rule").val(rules.includes(requested) ? requested : rules[0]);
    $("#schedule-action").val(action.enabled === false ? "false" : "true");

    syncScheduleTriggerFields();
    $("#schedule-form").prop("hidden", false);
    $("#schedule-name").trigger("focus");
  }

  function closeScheduleForm() {
    state.scheduleForm = { mode: "create", id: null };
    $("#schedule-form").prop("hidden", true);
    hideCronTooltip();
  }

  function saveSchedule(event) {
    if (event) event.preventDefault();
    if (state.pending.scheduleSave) return;

    const type = String($("#schedule-trigger-type").val());
    const schedule = {
      id: $("#schedule-id").val().trim(),
      name: $("#schedule-name").val().trim(),
      trigger: type === "once"
        ? { type: "once", at: fromLocalInputValue($("#schedule-at").val()) }
        : {
            type: "cron",
            expr: $("#schedule-expr").val().trim(),
            timezone: $("#schedule-timezone").val().trim() || "Europe/Warsaw"
          },
      action: {
        type: "set_rule",
        rule: $("#schedule-rule").val(),
        enabled: $("#schedule-action").val() === "true"
      }
    };

    if (!schedule.id) {
      toast("The schedule id (file name) is required.", true);
      $("#schedule-id").trigger("focus");
      return;
    }
    if (!schedule.name) {
      toast("The schedule name is required.", true);
      $("#schedule-name").trigger("focus");
      return;
    }
    if (type === "once" && !schedule.trigger.at) {
      toast("Pick the date and time for the one-shot.", true);
      $("#schedule-at").trigger("focus");
      return;
    }
    // A brand-new one-shot dated in the past would be stored and never run.
    if (type === "once" && state.scheduleForm.mode !== "edit") {
      const at = new Date(schedule.trigger.at);
      if (Number.isNaN(at.getTime()) || at.getTime() <= Date.now()) {
        toast("The one-shot moment must be in the future.", true);
        $("#schedule-at").trigger("focus");
        return;
      }
    }
    if (type === "cron" && !schedule.trigger.expr) {
      toast("The cron expression is required.", true);
      $("#schedule-expr").trigger("focus");
      return;
    }

    const editing = state.scheduleForm.mode === "edit";
    state.pending.scheduleSave = true;
    $("#schedule-save").prop("disabled", true);

    const request = editing
      ? writeJSON("PUT", "/schedules/" + encodeURIComponent(schedule.id), schedule)
      : writeJSON("POST", "/schedules", schedule);

    request
      .done(() => {
        toast(editing ? "Schedule updated." : "Schedule created.");
        closeScheduleForm();
        loadSchedules();
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot save the schedule"), true))
      .always(() => {
        state.pending.scheduleSave = false;
        $("#schedule-save").prop("disabled", false);
      });
  }

  function deleteSchedule(schedule) {
    const label = schedule.name || schedule.id;
    if (!window.confirm("Delete the schedule \"" + label + "\" (" + schedule.id + ".json)?")) return;
    if (state.pending.schedule[schedule.id]) return;
    state.pending.schedule[schedule.id] = true;

    $.ajax({ url: API + "/schedules/" + encodeURIComponent(schedule.id), method: "DELETE", cache: false })
      .done(() => {
        toast("Schedule deleted.");
        if (state.scheduleForm.id === schedule.id) closeScheduleForm();
        loadSchedules();
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot delete the schedule"), true))
      .always(() => { state.pending.schedule[schedule.id] = false; });
  }

  // Schedules live in files on the server, so a fire happens in the background:
  // poll them (nearly free - no adapter traffic) and, when a run shows up, pull
  // the rule states too so the Rules table stops looking stale.
  function newlyRanSchedules(previous, next) {
    const before = {};
    (Array.isArray(previous) ? previous : []).forEach((schedule) => { before[schedule.id] = schedule; });
    return (Array.isArray(next) ? next : []).filter((schedule) => {
      const previousRun = before[schedule.id] ? before[schedule.id].lastRun : null;
      return Boolean(schedule.lastRun) && String(schedule.lastRun) !== String(previousRun || "");
    });
  }

  // `background` polls stay silent (no spinner flash, no error toasts).
  function loadSchedules(background) {
    if (!background) $("#schedules-spinner").prop("hidden", false);
    return getJSON("/schedules")
      .done((data) => {
        const next = Array.isArray(data.schedules) ? data.schedules : [];
        const fired = Array.isArray(state.schedules) ? newlyRanSchedules(state.schedules, next) : [];

        state.schedules = next;
        state.schedulesDir = data.dir || "";
        state.schedulesLoadedAt = Date.now();
        renderSchedules();

        if (fired.length) {
          const label = fired.length === 1
            ? "\"" + (fired[0].name || fired[0].id) + "\" ran"
            : fired.length + " schedules ran";
          toast(label + " — refreshing the rules.");
          loadRules();
        }
      })
      .fail((xhr) => {
        // A missing store must not break the rest of the dashboard.
        if (xhr.status === 503) {
          state.schedules = [];
          state.schedulesDir = "";
          renderSchedules();
          return;
        }
        if (!background) toast(problemMessage(xhr, "Cannot load schedules"), true);
      })
      .always(() => {
        if (!background) $("#schedules-spinner").prop("hidden", true);
      });
  }

  // --- Firmware (published ESP32 images) ----------------------------------

  function formatBytes(bytes) {
    const value = Number(bytes);
    if (!Number.isFinite(value) || value < 0) return "—";
    if (value < 1024) return value + " B";
    if (value < 1024 * 1024) return (value / 1024).toFixed(1) + " KiB";
    return (value / (1024 * 1024)).toFixed(2) + " MiB";
  }

  function shortSha(sha) {
    const value = String(sha || "");
    return value ? value.slice(0, 12) + "…" : "—";
  }

  function firmwareMetaText() {
    if (!state.firmwareLoadedAt) return "not loaded yet";
    const count = Array.isArray(state.firmware) ? state.firmware.length : 0;
    return "loaded " + formatTime(state.firmwareLoadedAt) + " · " + count + " image(s)";
  }

  function renderFirmware() {
    const images = Array.isArray(state.firmware) ? state.firmware : [];
    const device = state.firmwareDevice;
    const $body = $("#firmware-body").empty();

    $("#firmware-meta").text(firmwareMetaText());
    if (state.firmwareLatest) {
      $("#firmware-latest")
        .text("latest " + state.firmwareLatest)
        .removeClass("badge--on badge--off badge--neutral")
        .addClass("badge--on");
    } else {
      $("#firmware-latest").text("—").removeClass("badge--on badge--off").addClass("badge--neutral");
    }

    const $device = $("#firmware-device").removeClass("firmware-device--update firmware-device--current");
    if (!device || !device.version) {
      $device.text("Device version unknown — waiting for the controller to report in.");
    } else {
      const parts = ["Device " + device.version];
      if (state.firmwareUpdateAvailable) {
        parts.push("update available → " + state.firmwareLatest);
        $device.addClass("firmware-device--update");
      } else if (state.firmwareLatest) {
        parts.push("up to date");
        $device.addClass("firmware-device--current");
      }
      if (device.reportedAt) {
        parts.push("reported " + formatDateTime(device.reportedAt));
      }
      $device.text(parts.join(" · "));
    }

    if (!images.length) {
      $("#firmware-empty").prop("hidden", false);
      return;
    }
    $("#firmware-empty").prop("hidden", true);

    // Newest first, so the current target sits at the top of the table.
    images.slice().reverse().forEach((image) => {
      const pending = Boolean(state.pending.firmware[image.version]);
      const $row = $("<tr>").attr("data-firmware", image.version);

      const $versionLine = $("<div>").addClass("rule-name-line");
      $("<span>").addClass("rule-name-text").text(image.version).appendTo($versionLine);
      if (state.firmwareLatest && image.version === state.firmwareLatest) {
        $("<span>").addClass("rule-one-shot").text("latest").appendTo($versionLine);
      }
      if (device && device.version && image.version === device.version) {
        $("<span>").addClass("rule-one-shot").text("installed").appendTo($versionLine);
      }
      const $versionCell = $("<td>").append(
        $("<div>").addClass("rule-name").append(
          $versionLine,
          $("<span>").addClass("rule-id").text(image.notes || "")
        )
      );

      const $sizeCell = $("<td>").text(formatBytes(image.size));

      const $shaCell = $("<td>").append(
        $("<code>").addClass("firmware-sha").attr("title", image.sha256 || "").text(shortSha(image.sha256))
      );

      const $uploadedCell = $("<td>").text(image.uploadedAt ? formatDateTime(image.uploadedAt) : "—");

      const $download = $("<a>", {
        class: "button button--small button--ghost",
        href: API + "/firmware/" + encodeURIComponent(image.version) + "/bin",
        download: image.version + ".bin",
        title: "Download the image for manual flashing"
      }).text("Download");
      const $delete = $("<button>", { type: "button", class: "button button--small button--danger" })
        .text("Delete")
        .prop("disabled", pending)
        .on("click", () => deleteFirmware(image));
      const $actionsCell = $("<td>").append(
        $("<div>").addClass("firmware-row-actions").append($download, $delete)
      );

      $row.append($versionCell, $sizeCell, $shaCell, $uploadedCell, $actionsCell).appendTo($body);
    });
  }

  // `background` polls stay silent (no spinner flash, no error toasts).
  function loadFirmware(background) {
    if (!background) $("#firmware-spinner").prop("hidden", false);
    return getJSON("/firmware")
      .done((data) => {
        state.firmware = Array.isArray(data.images) ? data.images : [];
        state.firmwareLatest = data.latest || "";
        state.firmwareDevice = data.device || null;
        state.firmwareUpdateAvailable = Boolean(data.updateAvailable);
        state.firmwareLoadedAt = Date.now();
        renderFirmware();
      })
      .fail((xhr) => {
        // A missing store must not break the rest of the dashboard.
        if (xhr.status === 503) {
          state.firmware = [];
          state.firmwareLatest = "";
          renderFirmware();
          return;
        }
        if (!background) toast(problemMessage(xhr, "Cannot load firmware"), true);
      })
      .always(() => {
        if (!background) $("#firmware-spinner").prop("hidden", true);
      });
  }

  function uploadFirmware(event) {
    if (event) event.preventDefault();
    if (state.pending.firmwareUpload) return;

    const version = String($("#firmware-version").val() || "").trim();
    const notes = String($("#firmware-notes").val() || "").trim();
    const fileInput = $("#firmware-file").get(0);
    const file = fileInput && fileInput.files ? fileInput.files[0] : null;

    if (!version) {
      toast("The firmware version is required.", true);
      $("#firmware-version").trigger("focus");
      return;
    }
    if (!file) {
      toast("Choose a .bin image to upload.", true);
      $("#firmware-file").trigger("focus");
      return;
    }

    const data = new FormData();
    data.append("version", version);
    data.append("notes", notes);
    data.append("file", file);

    state.pending.firmwareUpload = true;
    $("#firmware-upload").prop("disabled", true);
    $("#firmware-upload-state").text("uploading " + formatBytes(file.size) + "…");

    $.ajax({
      url: API + "/firmware",
      method: "POST",
      data: data,
      processData: false,
      contentType: false,
      cache: false
    })
      .done(() => {
        toast("Firmware " + version + " published.");
        $("#firmware-version").val("");
        $("#firmware-notes").val("");
        if (fileInput) fileInput.value = "";
        loadFirmware();
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot upload the firmware image"), true))
      .always(() => {
        state.pending.firmwareUpload = false;
        $("#firmware-upload").prop("disabled", false);
        $("#firmware-upload-state").text("");
      });
  }

  function deleteFirmware(image) {
    if (state.pending.firmware[image.version]) return;
    if (!window.confirm("Delete firmware " + image.version + " (" + image.version + ".bin)?")) return;
    state.pending.firmware[image.version] = true;

    $.ajax({ url: API + "/firmware/" + encodeURIComponent(image.version), method: "DELETE", cache: false })
      .done(() => {
        toast("Firmware " + image.version + " deleted.");
        loadFirmware();
      })
      .fail((xhr) => toast(problemMessage(xhr, "Cannot delete the firmware image"), true))
      .always(() => { state.pending.firmware[image.version] = false; });
  }

  function initStaticControls() {
    const $tabs = $("#config-tabs").empty();
    STANDALONE_CONFIG_GROUPS.forEach((group) => {
      const $tab = $("<button>", {
        type: "button",
        class: "tab",
        role: "tab",
        "data-group": group.key,
        "aria-selected": "false",
        "aria-label": group.humanLabel,
        title: group.humanLabel + " — controller setting",
        tabindex: "-1"
      }).text(group.label);
      $tab.on("click", () => {
        state.configGroup = group.key;
        renderConfigTabs();
        renderConfigFields();
      });
      $tab.appendTo($tabs);
    });

    const $resetList = $("#reset-mask-list").empty();
    RESET_BITS.forEach((bit) => {
      const $checkbox = $("<input>", { type: "checkbox", checked: true, "data-mask": bit.mask });
      $checkbox.on("change", updateResetMask);
      $("<label>").append($checkbox, document.createTextNode(" " + bit.label)).appendTo($resetList);
    });
    updateResetMask();

    const $ruleSelect = $("#schedule-rule").empty();
    Object.keys(RULE_INFO).forEach((name) => {
      $("<option>", { value: name }).text(name).appendTo($ruleSelect);
    });
    const $cronHelp = $("#cron-help");
    $cronHelp
      .on("mouseenter.scheduleHelp focus.scheduleHelp", () => showCronTooltip($cronHelp))
      .on("mouseleave.scheduleHelp blur.scheduleHelp", hideCronTooltip)
      .on("click.scheduleHelp", (event) => {
        event.preventDefault();
        event.stopPropagation();
        showCronTooltip($cronHelp);
      });

    $("#schedule-trigger-type").on("change", syncScheduleTriggerFields);
    $("#schedule-new").on("click", () => openScheduleForm(null));
    $("#schedule-cancel").on("click", closeScheduleForm);
    $("#schedule-form").on("submit", saveSchedule);
    $("#firmware-form").on("submit", uploadFirmware);
    syncScheduleTriggerFields();

    $("#refresh-all").on("click", () => refreshAll(true));
    $("#debug-apply").on("click", applyDebug);
    $("#debug-release").on("click", releaseDebug);
    renderDebugCard();
    $("#reset-config").on("click", resetConfig);
    bindRuleTooltipHandlers();
    renderEnergyChart();
    bindEnergyChartHandlers();
    renderConfigTabs();
    renderConfigFields();
  }

  function renderConfigTabs() {
    $("#config-tabs .tab").each(function () {
      const $tab = $(this);
      const active = $tab.data("group") === state.configGroup;
      $tab.toggleClass("is-active", active)
        .attr("aria-selected", active ? "true" : "false")
        .attr("tabindex", active ? "0" : "-1");
    });
  }

  function renderConfigRuleContext(group) {
    const $context = $("#config-rule-context").empty().removeClass("rule-context--no-rule");

    if (!group.rule) {
      $context.addClass("rule-context--no-rule")
        .text(group.humanLabel + " — controller setting, not an automation rule.");
      return;
    }

    $("<span>").text("Used by rule").appendTo($context);
    $("<strong>").text(group.rule).appendTo($context);

    const $info = $("<button>", {
      type: "button",
      class: "rule-info",
      "aria-label": "About " + group.rule,
      "aria-expanded": "false",
      "aria-describedby": "rule-tooltip"
    }).text("i");
    attachRuleInfoHandlers({ name: group.rule, id: group.ruleId }, $info);
    $info.appendTo($context);

    $("<span>").text("· " + group.humanLabel).appendTo($context);
  }

  function renderConfigFields() {
    const group = STANDALONE_CONFIG_GROUPS.find((item) => item.key === state.configGroup) || STANDALONE_CONFIG_GROUPS[0];
    const $fields = $("#config-fields").empty();
    const hasConfig = Boolean(state.config);

    renderConfigRuleContext(group);

    $("#config-empty").prop("hidden", hasConfig);
    $fields.prop("hidden", !hasConfig);

    if (!hasConfig) {
      setFreshness($("#config-freshness"), null);
      $("#config-meta").text(metaText("Configuration", state.configMeta));
      return;
    }

    group.fields.forEach((field) => configFieldNode(group, field).appendTo($fields));

    setFreshness($("#config-freshness"), state.configMeta);
    $("#config-meta").text(metaText("Configuration", state.configMeta));
    noteUpdate(state.configMeta);
  }

  function saveConfigField(group, field, $control, $button) {
    const key = group.key + "." + field.param;
    if (state.pending.config[key]) return;

    const scale = fieldScale(field);
    let value;

    if (Array.isArray(field.options)) {
      value = Number($control.val());
      if (!Number.isInteger(value)) {
        toast(field.label + ": choose a value.", true);
        return;
      }
    } else {
      const raw = $control.val();
      const display = Number(raw);
      if (raw === "" || !Number.isFinite(display)) {
        toast(field.label + " must be a number.", true);
        $control.trigger("focus");
        return;
      }
      if (scale === 1 && !Number.isInteger(display)) {
        toast(field.label + " must be a whole number.", true);
        $control.trigger("focus");
        return;
      }
      value = Math.round(display * scale);
      if (value < field.min || value > field.max) {
        toast(field.label + " must be between " + field.min / scale + " and " + field.max / scale + ".", true);
        $control.trigger("focus");
        return;
      }
    }

    state.pending.config[key] = true;
    $control.prop("disabled", true);
    $button.prop("disabled", true);

    writeJSON("PUT", "/watertank/config", {
      group: group.key,
      param: field.param,
      value: value
    })
      .done(() => {
        setPath(state.config, field.path, value);
        toast(field.label + " saved.");
        // Re-pull the whole dashboard so every dependent view stays in sync.
        refreshAll(false);
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot save " + field.label), true);
      })
      .always(() => {
        state.pending.config[key] = false;
        if ($control.closest("body").length) $control.prop("disabled", false);
        if ($button.closest("body").length) $button.prop("disabled", false);
      });
  }

  function updateResetMask() {
    let mask = 0;
    $("#reset-mask-list input:checked").each(function () {
      mask |= Number($(this).data("mask"));
    });
    const hex = "0x" + mask.toString(16).toUpperCase().padStart(4, "0");
    $("#reset-mask-preview").text("mask " + hex);
    $("#reset-config").prop("disabled", state.pending.reset || mask === 0);
  }
function resetConfig() {
    if (state.pending.reset) return;
    let mask = 0;
    $("#reset-mask-list input:checked").each(function () {
      mask |= Number($(this).data("mask"));
    });
    if (!mask) return;
    if (!window.confirm("Reset the selected configuration groups to adapter defaults?")) return;

    state.pending.reset = true;
    updateResetMask();
    writeJSON("POST", "/watertank/config/reset", { mask: mask })
      .done(() => {
        toast("Configuration reset requested. Refreshing values…");
        window.setTimeout(loadConfig, 1200);
        window.setTimeout(loadConfig, 5000);
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot reset configuration"), true);
      })
      .always(() => {
        state.pending.reset = false;
        updateResetMask();
      });
  }
function handleReadFailure(xhr, resource) {
    if (xhr.status === 0) {
      markOffline();
      showAlert(problemMessage(xhr, "Cannot read " + resource) + " Widgets are showing the last known values.");
      return;
    }
    if (xhr.status === 503) {
      if (resource === "status") renderStatus();
      if (resource === "rules") renderRules();
      if (resource === "config") renderConfigFields();
      if (resource === "energy") renderEnergy();
      if (resource === "energy history") renderEnergyChart();
      if (!state.status && !state.rules && !state.config && !state.energy) markWaiting();

      // The adapter may still be warming up; retry the missing resource sooner
      // than the regular polling interval.
      if (resource === "status" && !state.status) window.setTimeout(loadStatus, 3000);
      if (resource === "rules" && !state.rules) window.setTimeout(loadRules, 3000);
      if (resource === "config" && !state.config) window.setTimeout(loadConfig, 3000);
      if (resource === "energy" && !state.energy) window.setTimeout(loadEnergy, 3000);
      if (resource === "energy history" && !state.energyHistory.length) window.setTimeout(loadEnergyHistory, 3000);
      return;
    }
    markOnline();
    showAlert(problemMessage(xhr, "Cannot read " + resource));
  }

  function loadStatus() {
    return getJSON("/watertank/status")
      .done((data) => {
        state.status = data;
        state.statusMeta = data.meta || null;
        renderStatus();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "status"));
  }

  function loadEnergy() {
    return getJSON("/energy/current")
      .done((data) => {
        state.energy = data;
        renderEnergy();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "energy"));
  }

  function loadEnergyHistory() {
    return getJSON("/energy/history")
      .done((data) => {
        const capacity = finiteNumber(data.capacity) && data.capacity > 0 ? Math.floor(data.capacity) : ENERGY_HISTORY_LIMIT;
        state.energyHistoryCapacity = capacity;
        state.energyHistory = normalizeEnergyHistory(data.points, capacity);
        energyChartHover = null;
        renderEnergyChart();
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "energy history"));
  }

  // Rules are read on demand (not streamed): WATER_TANK_RULE_STATE is pulled on
  // the first page load, from the topbar Refresh, and again after any rule or
  // rule-config command - never on a background interval.
  function loadRules() {
    $("#rules-spinner").prop("hidden", false);
    return getJSON("/watertank/rules")
      .done((data) => {
        state.rules = Array.isArray(data.rules) ? data.rules : [];
        state.rulesMeta = data.meta || null;
        renderRules();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "rules"))
      .always(() => $("#rules-spinner").prop("hidden", true));
  }

  function loadConfig() {
    $("#config-spinner").prop("hidden", false);
    return getJSON("/watertank/config")
      .done((data) => {
        state.config = data;
        state.configMeta = data.meta || null;
        renderConfigFields();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "config"))
      .always(() => $("#config-spinner").prop("hidden", true));
  }

  function loadHealth() {
    $.ajax({
      url: "/health",
      method: "GET",
      dataType: "json",
      cache: false
    })
      .done((data) => {
        const version = data && data.version ? data.version : "dev";
        const commit = data && data.commit && data.commit !== "unknown" ? " · " + data.commit.slice(0, 7) : "";
        $("#version").text(version + commit);
      })
      .fail(() => $("#version").text("version unknown"));
  }

  // Refreshes every view. The topbar button stays disabled with a spinner until
  // all in-flight requests settle (on-demand rules/config reads can take a few
  // seconds because the adapter staggers subscription start times).
  function refreshAll(manual) {
    if (manual) toast("Refreshing data…");
    const $button = $("#refresh-all").prop("disabled", true);
    $("#refresh-spinner").prop("hidden", false);
    $.when(loadStatus(), loadEnergy(), loadEnergyHistory(), loadRules(), loadConfig(), loadSchedules(), loadFirmware())
      .always(() => {
        $button.prop("disabled", false);
        $("#refresh-spinner").prop("hidden", true);
      });
  }

  function startPolling() {
    refreshAll(false);
    window.setInterval(() => {
      if (document.hidden) return;
      loadStatus();
      loadEnergy();
    }, POLL_STATUS_MS);
    window.setInterval(() => {
      if (document.hidden) return;
      loadConfig();
      loadEnergyHistory();
      loadSchedules(true);
      loadFirmware(true);
    }, POLL_SLOW_MS);
    document.addEventListener("visibilitychange", () => {
      if (!document.hidden) refreshAll(false);
    });
    window.setInterval(renderMetaAges, 1000);
    renderMetaAges();
  }

  $(function () {
    initStaticControls();
    loadHealth();
    startPolling();
  });
})(jQuery);