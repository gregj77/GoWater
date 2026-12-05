(function ($) {
  "use strict";

  const API = "/api/v1";
  const POLL_STATUS_MS = 12000;
  const POLL_SLOW_MS = 60000;
  const ENERGY_SCALE_W = 5000;
  const MAX_TEMP_C = 90;

  const TEMPERATURE_COLOR_STOPS = [
    { at: 0, rgb: [37, 99, 235] },
    { at: 0.25, rgb: [34, 211, 238] },
    { at: 0.5, rgb: [52, 211, 153] },
    { at: 0.7, rgb: [251, 191, 36] },
    { at: 1, rgb: [251, 113, 133] }
  ];

  // Mirrors models.BoilerSetpoint; the backend validates every command.
  const SETPOINTS = [
    { name: "REQUEST_25_CELSIUS", value: 25, label: "25°C" },
    { name: "REQUEST_35_CELSIUS", value: 35, label: "35°C" },
    { name: "REQUEST_45_CELSIUS", value: 45, label: "45°C" },
    { name: "REQUEST_55_CELSIUS", value: 55, label: "55°C" },
    { name: "REQUEST_65_CELSIUS", value: 65, label: "65°C" },
    { name: "REQUEST_75_CELSIUS", value: 75, label: "75°C" },
    { name: "SWITCH_OFF", value: 90, label: "OFF", off: true }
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
      label: "DISPLAY",
      humanLabel: "Display zones",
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
      ruleId: 32768,
      fields: [
        { param: "sensorTimeoutMin", label: "Sensor timeout", path: ["boiler", "sensorTimeoutMin"], min: 0, max: 255, unit: "min", hint: "Sensor loss timeout." },
        { param: "efficiencyTimeoutMin", label: "Efficiency timeout", path: ["boiler", "efficiencyTimeoutMin"], min: 0, max: 255, unit: "min", hint: "Efficiency monitoring timeout." }
      ]
    }
  ];

  // Bits accepted by POST /watertank/config/reset.
  const RESET_BITS = [
    { mask: 1, label: "Minimum temperature" },
    { mask: 2, label: "High production" },
    { mask: 4, label: "Hot water boost" },
    { mask: 8, label: "Legionella" },
    { mask: 16, label: "Low temperature boost" },
    { mask: 32, label: "Display" },
    { mask: 32768, label: "Boiler control" }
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
      description: "One-shot hot water boost. Requests 65 °C from the boiler, then switches off and disables itself when 65 °C is reached.",
      activation: "Immediately when enabled — the boiler is requested at 65 °C.",
      reset: "Top temperature ≥ 65 °C → boiler OFF and the rule disables itself. Disabling the rule also sends boiler OFF.",
      fixedConfig: "Fixed target 65 °C. No configurable parameters."
    },
    LEGIONELLA: {
      defaultState: "Inactive",
      description: "Anti-legionella thermal disinfection. Heats the tank to 75 °C, confirms at least 70 °C, holds that temperature for 15 minutes, then finishes and switches off.",
      activation: "Immediately when enabled — the boiler is requested at 75 °C.",
      reset: "Top ≥ 70 °C starts the 15-minute hold; after the hold, boiler OFF and self-disable. If top drops to ≤ 65 °C during the hold, warm-up restarts.",
      fixedConfig: "Fixed warm-up 75 °C, hold ≥ 70 °C for 15 min. No configurable parameters."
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
      activation: "Any boiler setpoint request; the highest target wins. The boiler idles at 90 °C (OFF) when no request is active.",
      reset: "All requests released → 90 °C idle. A configured sensor timeout or efficiency fault stops the output. Disabling sends idle.",
      notes: "The aggregator must stay enabled for any rule to control the boiler hardware."
    }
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
    heatPumpCommand: null,
    configGroup: CONFIG_GROUPS[0].key,
    lastUpdateAt: null,
    pending: {
      boiler: false,
      heatpump: false,
      reset: false,
      rules: {},
      config: {}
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
    $("#rules-meta").text(metaText("Rules", state.rulesMeta));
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
      $("#top-temperature, #bottom-temperature, #top-status, #bottom-status, #status-boiler-output, #status-heatpump").text("—");
      $("#top-bar, #bottom-bar").css("width", "0%");
      $("#tank-fill").css({ height: "0%", background: "", borderTopColor: "" }).removeClass("tank-fill--warm tank-fill--hot");
      $("#tank-top-marker, #tank-bottom-marker").css({ bottom: "0%", borderColor: "" }).find("span").text("—");
      $("#tank-top-dot, #tank-bottom-dot").css({ background: "", color: "" });
      $("#tank-top-legend").text("Top —");
      $("#tank-bottom-legend").text("Bottom —");
      setFreshness($("#status-freshness"), null);
      $("#status-meta").text(metaText("Controller", null));
      $("#boiler-current").text("—").removeClass("badge--on badge--off badge--warning").addClass("badge--neutral");
      $("#heatpump-badge").text("—").removeClass("badge--on badge--off").addClass("badge--neutral");
      $("#heatpump-label").text("Waiting for state");
      $("#heatpump-toggle").prop("checked", false).prop("disabled", true);
      $("#status-boiler-hint, #status-heatpump-hint").text("—");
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

    const boilerOff = finiteNumber(boiler.outputTemperature) && boiler.outputTemperature >= 89.9;
    $("#status-boiler-output").text(boilerOff ? "OFF" : formatTemperature(boiler.outputTemperature));
    $("#status-boiler-hint").text(boilerOff ? "Gas boiler is at idle" : "Live ramped analog output");
    const relayOn = effectiveHeatPumpRelay(status);
    $("#status-heatpump").text(relayOn ? "ON" : "OFF");
    $("#status-heatpump-hint").text(relayOn ? "Relay is closed" : "Relay is open");

    setFreshness($("#status-freshness"), status.meta);
    $("#status-meta").text(metaText("Controller", status.meta));
    noteUpdate(status.meta);
    renderBoilerState(status);
    renderHeatPumpState(status);
  }

  function renderBoilerState(status) {
    const output = status && status.boiler ? status.boiler.outputTemperature : null;
    const off = finiteNumber(output) && output >= 89.9;
    const $current = $("#boiler-current");
    $current.text(off ? "OFF" : formatTemperature(output))
      .removeClass("badge--on badge--off badge--warning badge--neutral")
      .addClass(off ? "badge--off" : "badge--on");

    // These buttons are commands, not state. The live output ramps toward the
    // requested temperature, so it must not highlight a setpoint button.
    $("#boiler-buttons .setpoint-button").removeClass("is-active").removeAttr("aria-pressed");
    $("#boiler-meta").text(off
      ? "Live output is at idle (90 °C). Buttons send manual requests."
      : "Live boiler output; the controller ramps toward the requested temperature.");
    if (ruleIsEnabled("BOILER_CONTROL") === false) {
      $("#boiler-meta").text("BOILER_CONTROL is disabled — manual requests are accepted but ignored by the controller.");
    }
  }

  function effectiveHeatPumpRelay(status) {
    const command = state.heatPumpCommand;
    if (command && Date.now() < command.until) return Boolean(command.value);
    return Boolean(status && status.heatPump && status.heatPump.relayOn);
  }

  function ruleIsEnabled(name) {
    const rule = (state.rules || []).find((item) =>
      String(item.name || "").toUpperCase() === String(name || "").toUpperCase()
    );
    return rule ? Boolean(rule.isEnabled) : null;
  }

  function renderHeatPumpState(status) {
    const relayOn = effectiveHeatPumpRelay(status);
    $("#heatpump-toggle").prop("checked", relayOn).prop("disabled", state.pending.heatpump || !status);
    $("#heatpump-badge").text(relayOn ? "ON" : "OFF")
      .removeClass("badge--on badge--off badge--warning badge--neutral")
      .addClass(relayOn ? "badge--on" : "badge--off");
    $("#heatpump-label").text(relayOn ? "Relay is closed" : "Relay is open");
    if (ruleIsEnabled("HEAT_PUMP_CONTROL") === false) {
      $("#heatpump-meta").text("HEAT_PUMP_CONTROL is disabled — relay commands are ignored by the controller.");
    } else {
      $("#heatpump-meta").text(status && status.meta ? metaText("Relay", status.meta) : "The switch follows the last adapter read.");
    }
  }

  function renderEnergy() {
    const energy = state.energy;
    if (!energy) {
      $("#energy-watts").text("—");
      $("#energy-direction").text("idle").removeClass("badge--import badge--export badge--neutral").addClass("badge--neutral");
      $("#energy-bar").css("width", "0%").removeClass("energy-gauge-fill--export");
      $("#energy-meta").text(metaText("Meter", null));
      return;
    }

    const watts = finiteNumber(energy.watts) ? energy.watts : 0;
    const exportEnergy = watts < 0;
    const idle = watts === 0;
    $("#energy-watts").text(formatWatts(watts));
    $("#energy-direction")
      .text(idle ? "idle" : (exportEnergy ? "export" : "import"))
      .removeClass("badge--import badge--export badge--neutral")
      .addClass(idle ? "badge--neutral" : (exportEnergy ? "badge--export" : "badge--import"));
    $("#energy-bar")
      .css("width", clamp((Math.abs(watts) / ENERGY_SCALE_W) * 100, 0, 100) + "%")
      .toggleClass("energy-gauge-fill--export", exportEnergy);
    $("#energy-meta").text(metaText("Meter", energy.meta));
    noteUpdate(energy.meta);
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
    const anchorRect = $anchor[0].getBoundingClientRect();
    const tooltipRect = $tooltip[0].getBoundingClientRect();
    const margin = 12;
    let left = anchorRect.left + anchorRect.width / 2 - tooltipRect.width / 2;
    left = clamp(left, margin, Math.max(margin, window.innerWidth - tooltipRect.width - margin));
    let top = anchorRect.bottom + 8;
    if (top + tooltipRect.height > window.innerHeight - margin) {
      top = anchorRect.top - tooltipRect.height - 8;
    }
    top = clamp(top, margin, Math.max(margin, window.innerHeight - tooltipRect.height - margin));

    $tooltip.css({ left: left + "px", top: top + "px", visibility: "visible" });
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
  }

  function renderRules() {
    hideRuleTooltip();
    const rules = Array.isArray(state.rules) ? state.rules : [];
    const $body = $("#rules-body").empty();

    if (!rules.length) {
      $("#rules-empty").prop("hidden", false).text("Waiting for rules from the adapter.");
      $("#rules-count").text("—").removeClass("badge--on badge--off").addClass("badge--neutral");
      $("#rules-meta").text(metaText("Rules", state.rulesMeta));
      return;
    }

    $("#rules-empty").prop("hidden", true);

    rules.forEach((rule) => {
      const $row = $("<tr>").attr("data-rule", rule.name);
      const $nameCell = $("<td>");
      const $nameLine = $("<div>").addClass("rule-name-line");
      $("<span>").addClass("rule-name-text").text(rule.name).appendTo($nameLine);

      const $info = $("<button>", {
        type: "button",
        class: "rule-info",
        "aria-label": "About " + rule.name,
        "aria-expanded": "false",
        "aria-describedby": "rule-tooltip"
      }).text("i");
      attachRuleInfoHandlers(rule, $info);
      $info.appendTo($nameLine);

      $("<div>").addClass("rule-name")
        .append($nameLine, $("<span>").addClass("rule-id").text("id " + rule.id))
        .appendTo($nameCell);

      const $activeCell = $("<td>").append(
        $("<span>")
          .addClass("badge " + (rule.isActive ? "badge--on" : "badge--off"))
          .text(rule.isActive ? "Active" : "Inactive")
      );

      const $toggle = $("<input>", {
        type: "checkbox",
        checked: Boolean(rule.isEnabled),
        disabled: Boolean(state.pending.rules[rule.name]),
        "aria-label": "Enable " + rule.name
      });
      $toggle.on("change", function () { setRule(rule, $(this)); });

      const $enabledCell = $("<td>").append(
        $("<label>").addClass("rule-toggle").append($toggle)
      );

      $row.append($nameCell, $activeCell, $enabledCell).appendTo($body);
    });

    const enabledCount = rules.filter((rule) => rule.isEnabled).length;
    $("#rules-count")
      .text(enabledCount + "/" + rules.length + " enabled")
      .removeClass("badge--on badge--off badge--neutral")
      .addClass(enabledCount > 0 ? "badge--on" : "badge--neutral");
    $("#rules-meta").text(metaText("Rules", state.rulesMeta));
    noteUpdate(state.rulesMeta);
    if (state.status) {
      renderBoilerState(state.status);
      renderHeatPumpState(state.status);
    }
  }

  function setRule(rule, $input) {
    const name = rule.name;
    if (state.pending.rules[name]) return;

    const enabled = $input.prop("checked");
    state.pending.rules[name] = true;
    $input.prop("disabled", true);

    writeJSON("PUT", "/watertank/rules/" + encodeURIComponent(name), { enabled: enabled })
      .done(() => {
        rule.isEnabled = enabled;
        toast(name + " " + (enabled ? "enabled" : "disabled") + ".");
        renderRules();
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot update rule " + name), true);
        renderRules();
      })
      .always(() => {
        state.pending.rules[name] = false;
        if ($input.closest("body").length) $input.prop("disabled", false);
      });
  }

  function initStaticControls() {
    const $boilerButtons = $("#boiler-buttons").empty();
    SETPOINTS.forEach((setpoint) => {
      const $button = $("<button>", {
        type: "button",
        class: "setpoint-button" + (setpoint.off ? " setpoint-button--off" : ""),
        "data-value": setpoint.value,
        title: "Send manual request: " + setpoint.label
      }).text(setpoint.label);
      $button.on("click", () => setBoiler(setpoint, $button));
      $button.appendTo($boilerButtons);
    });

    const $tabs = $("#config-tabs").empty();
    CONFIG_GROUPS.forEach((group) => {
      const $tab = $("<button>", {
        type: "button",
        class: "tab",
        role: "tab",
        "data-group": group.key,
        "aria-selected": "false",
        "aria-label": group.humanLabel + (group.rule ? " — rule " + group.rule : " — display only"),
        title: group.humanLabel + (group.rule ? " — used by rule " + group.rule : " — display only"),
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

    $("#heatpump-toggle").on("change", function () {
      setHeatPump($(this).prop("checked"), $(this));
    });
    $("#refresh-all").on("click", () => refreshAll(true));
    $("#reset-config").on("click", resetConfig);
    bindRuleTooltipHandlers();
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
        .text("DISPLAY — display thresholds only; this group is not an automation rule.");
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
    const group = CONFIG_GROUPS.find((item) => item.key === state.configGroup) || CONFIG_GROUPS[0];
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

    group.fields.forEach((field) => {
      const key = group.key + "." + field.param;
      const value = getPath(state.config, field.path);
      const $input = $("<input>", {
        type: "number",
        min: field.min,
        max: field.max,
        step: 1,
        value: finiteNumber(value) ? value : "",
        "data-group": group.key,
        "data-param": field.param,
        "aria-label": group.label + ": " + field.label
      });
      $input.prop("disabled", Boolean(state.pending.config[key]));

      const $button = $("<button>", { type: "button", class: "button" }).text("Save");
      $button.prop("disabled", Boolean(state.pending.config[key]));

      const save = () => saveConfigField(group, field, $input, $button);
      $button.on("click", save);
      $input.on("keydown", (event) => {
        if (event.key === "Enter") {
          event.preventDefault();
          save();
        }
      });

      const $label = $("<label>").append(
        $("<strong>").text(field.label),
        $("<span>").text(field.hint)
      );

      const $row = $("<div>").addClass("config-input-row").append(
        $input,
        $("<span>").addClass("config-unit").text(field.unit),
        $button
      );

      $("<div>").addClass("config-field").append($label, $row).appendTo($fields);
    });

    setFreshness($("#config-freshness"), state.configMeta);
    $("#config-meta").text(metaText("Configuration", state.configMeta));
    noteUpdate(state.configMeta);
  }

  function saveConfigField(group, field, $input, $button) {
    const key = group.key + "." + field.param;
    if (state.pending.config[key]) return;

    const raw = $input.val();
    const value = Number(raw);
    if (raw === "" || !Number.isInteger(value) || value < field.min || value > field.max) {
      toast(field.label + " must be an integer between " + field.min + " and " + field.max + ".", true);
      $input.trigger("focus");
      return;
    }

    state.pending.config[key] = true;
    $input.prop("disabled", true);
    $button.prop("disabled", true);

    writeJSON("PUT", "/watertank/config", {
      group: group.key,
      param: field.param,
      value: value
    })
      .done(() => {
        setPath(state.config, field.path, value);
        toast(field.label + " saved.");
        renderConfigFields();
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot save " + field.label), true);
      })
      .always(() => {
        state.pending.config[key] = false;
        if ($input.closest("body").length) $input.prop("disabled", false);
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
function setBoiler(setpoint, $button) {
    if (state.pending.boiler) return;
    state.pending.boiler = true;
    $("#boiler-buttons .setpoint-button").prop("disabled", true);
    $button.attr("aria-busy", "true");

    writeJSON("PUT", "/watertank/boiler", { setpoint: setpoint.name })
      .done(() => {
        // outputTemperature is a live, ramped value returned by the controller.
        // Never mirror the requested setpoint into it locally.
        toast("Manual boiler request sent: " + setpoint.label + ". Output will ramp toward it.");
        window.setTimeout(loadStatus, 1200);
      })
      .fail((xhr) => {
        toast(problemMessage(xhr, "Cannot change the boiler setpoint"), true);
      })
      .always(() => {
        state.pending.boiler = false;
        $("#boiler-buttons .setpoint-button").prop("disabled", false);
        $button.removeAttr("aria-busy");
      });
  }

  function setHeatPump(on, $input) {
    if (state.pending.heatpump) return;
    state.pending.heatpump = true;
    $input.prop("disabled", true);

    writeJSON("PUT", "/watertank/heatpump", { on: on })
      .done(() => {
        state.heatPumpCommand = { value: on, until: Date.now() + 15000 };
        if (state.status && state.status.heatPump) {
          state.status.heatPump.relayOn = on;
        }
        toast("Heat pump " + (on ? "enabled" : "disabled") + ".");
        // The backend masks stale stream data right after the command. Give the
        // UI a moment before refreshing, otherwise the switch can briefly show
        // the previous relay state from the stream cache.
        window.setTimeout(loadStatus, 1500);
      })
      .fail((xhr) => {
        state.heatPumpCommand = null;
        toast(problemMessage(xhr, "Cannot change the heat pump"), true);
      })
      .always(() => {
        state.pending.heatpump = false;
        if (state.status) renderHeatPumpState(state.status);
        else $input.prop("disabled", true);
      });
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
      if (!state.status && !state.rules && !state.config && !state.energy) markWaiting();

      // The adapter may still be warming up; retry the missing resource sooner
      // than the regular polling interval.
      if (resource === "status" && !state.status) window.setTimeout(loadStatus, 3000);
      if (resource === "rules" && !state.rules) window.setTimeout(loadRules, 3000);
      if (resource === "config" && !state.config) window.setTimeout(loadConfig, 3000);
      if (resource === "energy" && !state.energy) window.setTimeout(loadEnergy, 3000);
      return;
    }
    markOnline();
    showAlert(problemMessage(xhr, "Cannot read " + resource));
  }

  function loadStatus() {
    getJSON("/watertank/status")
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
    getJSON("/energy/current")
      .done((data) => {
        state.energy = data;
        renderEnergy();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "energy"));
  }

  function loadRules() {
    getJSON("/watertank/rules")
      .done((data) => {
        state.rules = Array.isArray(data.rules) ? data.rules : [];
        state.rulesMeta = data.meta || null;
        renderRules();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "rules"));
  }

  function loadConfig() {
    getJSON("/watertank/config")
      .done((data) => {
        state.config = data;
        state.configMeta = data.meta || null;
        renderConfigFields();
        noteUpdate(data.meta);
        markOnline();
      })
      .fail((xhr) => handleReadFailure(xhr, "config"));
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

  function refreshAll(manual) {
    const $button = $("#refresh-all").prop("disabled", true);
    if (manual) toast("Refreshing data…");
    loadStatus();
    loadEnergy();
    loadRules();
    loadConfig();
    window.setTimeout(() => $button.prop("disabled", false), 900);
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
      loadRules();
      loadConfig();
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