"use strict";
const $ = (id) => document.getElementById(id);
let settings,
  checkins = {},
  commandCounters = {commands:{}},
  history = [],
  dirty = false,
  connected = false;
const labels = {
 raid: "Incoming raid",
  follow: "New followers",
  bits: "Bits & cheers",
  subscription: "Subscriptions",
  gift: "Gift subscriptions",
  resub: "Resubscriptions",
  redeem: "Channel point redeems",
};
const hints = {
 raid: "{user} · {count}",
  follow: "{user}",
  bits: "{user} · {bits}",
  subscription: "{user} · {tier}",
  gift: "{user} · {count}",
  resub: "{user} · {months} · {tier}",
  redeem: "{user} · {reward}",
};
const icons = {
 raid: "⚑",
  follow: "♡",
  bits: "◇",
  subscription: "★",
  gift: "✧",
  resub: "↻",
  redeem: "◈",
};
let noticeTimer;
function notice(text, error = false) {
  updateSaveState();
  $("notice").hidden = false;
  $("notice").textContent = text;
  $("notice").classList.toggle("error", error);
  clearTimeout(noticeTimer);
  noticeTimer = setTimeout(
    () => ($("notice").hidden = true),
    error ? 15000 : 5000,
  );
}
async function api(path, method = "GET", body) {
  const res = await fetch(path, {
    method,
    headers: { "Content-Type": "application/json", "X-Streamdesk": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) throw new Error(await res.text());
  return res.json();
}
function node(tag, cls, text) {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text !== undefined) el.textContent = text;
  return el;
}
function field(parent, title, type, value, onchange, attrs = {}) {
  const label = node("label", "", title);
  if (type === 'checkbox') label.classList.add('switch-label');
  const input = node(type === "select" ? "select" : "input");
  if (type !== "select") input.type = type;
  if (type === "checkbox") input.checked = value;
  else input.value = value;
  for (const [k, v] of Object.entries(attrs)) input.setAttribute(k, v);
  input.addEventListener("input", () => {
    onchange(
      type === "checkbox"
        ? input.checked
        : type === "number"
          ? Number(input.value)
          : input.value,
    );
    dirty = true;
  });
  label.append(input);
  parent.append(label);
  return input;
}
function selectOptions(input, options, value) {
  for (const [v, t] of options) {
    const op = node("option", "", t);
    op.value = v;
    input.append(op);
  }
  input.value = value;
}
function renderRule(parent, key, rule, title, remove, previewData={}) {
  const card = node("div", "panel alert-card" + (remove ? " reward-card" : ""));
  const top = node("div", "card-top");
  const heading = node("h3", "", (icons[key] || "◈") + "  " + title);
  top.append(heading);
  const toggle = node("input");
  toggle.type = "checkbox";
  toggle.checked = rule.enabled;
  toggle.setAttribute("aria-label", `Enable ${title}`);
  toggle.onchange = () => {
    rule.enabled = toggle.checked;
    dirty = true;
  };
  if(key !== 'command' && key !== 'firstchat') top.append(toggle);
  card.append(top);
  field(card, "Show notification", "checkbox", !rule.hideNotification, v => {rule.hideNotification = !v});
  field(
    card,
    "Alert message",
    "text",
    rule.template,
    (v) => (rule.template = v),
    { maxlength: 240, required: "" },
  );
  const fields = node("div", "card-fields");
  field(
    fields,
    "Duration (seconds)",
    "number",
    rule.duration,
    (v) => (rule.duration = v),
    { min: 2, max: 120, required: "" },
  );
  field(fields, "Accent", "color", rule.color, (v) => (rule.color = v));
  if (key === "bits")
    field(
      fields,
      "Minimum bits",
      "number",
      rule.minBits,
      (v) => (rule.minBits = v),
      { min: 0, max: 1000000, required: "" },
    );
  card.append(fields, node("p", "hint", key === 'firstchat' ? '{user} · {channel}. Preview plays the saved alert without sending chat or marking the user as greeted.' : key === 'command' ? '{user} · {channel} · {lifetime} · {stream}. Counter placeholders require count tracking. Preview uses sample counts and never sends a chat reply.' : hints[key === "bits-override" ? "bits" : key] || hints.redeem));
  mediaFields(card,rule,key);
  const preview=node("button","","Preview saved alert");preview.type="button";preview.onclick=async()=>{try{await api("/api/test","POST",{text:$("preview-text").value,kind:key==="bits-override"?"bits":key,...previewData,...(key==="bits-override"?{bits:rule.amount}:{}),...(key==="redeem"&&rule.id?{rewardId:rule.id}:{})});notice("Preview sent to OBS using saved settings.")}catch(e){notice(e.message,true)}};card.append(preview);
  if (remove && key !== "bits-override") {
    const actions = node("div", "checkin-actions");
    field(actions, "Count check-ins per viewer", "checkbox", !!rule.checkin, (v) => {
      rule.checkin = v;
      replyField.disabled = !v;
    });
    const replyField = field(actions, "Check-in chat reply", "text", rule.checkinReply || "{user}, check-in #{checkins}! Welcome in!", (v) => (rule.checkinReply = v), {maxlength:400});
    replyField.disabled = !rule.checkin;
    actions.append(node("p", "hint", "{user} · {checkins} · {reward}. Each redemption adds one lifetime check-in for that viewer and sends a bot reply. Enabled alerts punch the next beet on a two-row, ten-beet card, starting a fresh card after every ten check-ins. Counting is independent of the alert toggle; previews show the first punch and never count."));
    const counts = node("div", "checkin-counts");
    counts.dataset.rewardId = rule.id;
    actions.append(counts);
    card.append(actions);
    const b = node("button", "remove", "Remove override");
    b.type = "button";
    b.onclick = remove;
    card.append(b);
  }
  if(remove && key === "bits-override"){const b=node("button","remove","Remove bits override");b.type="button";b.onclick=remove;card.append(b)}
  parent.append(card);
}
function renderRewards() {
  $("reward-list").replaceChildren();
  settings.rewards.forEach((r, index) =>
    renderRule($("reward-list"), "redeem", r, r.title || r.id, () => {
      settings.rewards.splice(index, 1);
      dirty = true;
      renderRewards();
    }),
  );
  renderCheckins();
}
function renderCheckins() {
  document.querySelectorAll(".checkin-counts").forEach((container) => {
    container.replaceChildren();
    const viewers = Object.values(checkins[container.dataset.rewardId] || {}).sort((a,b) => b.count-a.count || a.name.localeCompare(b.name));
    if (!viewers.length) {
      container.append(node("p", "hint", "No check-ins recorded yet."));
      return;
    }
    const details = node("details");
    details.append(node("summary", "", "Viewer check-ins"));
    const list = node("ul");
    viewers.forEach((v) => list.append(node("li", "", `${v.name}: ${v.count}`)));
    details.append(list);
    container.append(details);
  });
}
function renderFirstChats() {
  const root=$('first-chat-list');root.replaceChildren();settings.firstChats||=[];
  if(!settings.firstChats.length)root.append(node('p','hint','No first-chat users yet. Add a user to create a greeting.'));
  settings.firstChats.forEach((g,index)=>{
    const card=node('div','panel first-chat-card');
    field(card,'Twitch username','text',g.login,v=>{g.login=v.trim().replace(/^@/,'').toLowerCase()},{maxlength:25,pattern:'[a-zA-Z0-9_]{1,25}',required:''});
    field(card,'Enable greeting','checkbox',g.enabled,v=>{g.enabled=v});
    field(card,'Send chat message','checkbox',g.messageEnabled,v=>{g.messageEnabled=v;reply.disabled=!v;reply.required=v});
    const reply=field(card,'Chat message','text',g.message,v=>{g.message=v},{maxlength:400});
    reply.disabled=!g.messageEnabled;reply.required=g.messageEnabled;
    field(card,'Enable First-chat alert','checkbox',g.alert.enabled,v=>{g.alert.enabled=v;dirty=true;renderFirstChats()});
    const alertDetails=node('details','optional-alert-settings');alertDetails.open=g.alert.enabled;alertDetails.append(node('summary','','Alert appearance & media'));
    renderRule(alertDetails,'firstchat',g.alert,'First-chat alert',null,{get login(){return g.login}});card.append(alertDetails);
    const remove=node('button','remove','Remove user');remove.type='button';remove.onclick=()=>{settings.firstChats.splice(index,1);dirty=true;renderFirstChats()};card.append(remove);root.append(card);
  });
}
function renderCommands() {
  $("command-list").replaceChildren();
  if (!settings.commands.length)
    $("command-list").append(
      node("p", "hint", "No chat replies yet. Add a command to get started."),
    );
  settings.commands.forEach((c, index) => {
    const row = node("div", "command-row");
    const enabled = node("input");
    enabled.type = "checkbox";
    enabled.checked = c.enabled;
    enabled.setAttribute("aria-label", `Enable ${c.name}`);
    enabled.onchange = () => {
      c.enabled = enabled.checked;
      dirty = true;
    };
    row.append(enabled);
    field(row, "Command", "text", c.name, (v) => (c.name = v), {
      pattern: "![a-z0-9_]{1,30}",
      maxlength: 31,
      required: "",
    });
    field(row, "Reply", "text", c.reply, (v) => (c.reply = v), {
      maxlength: 400,
      required: "",
    });
    field(row, "Cooldown (s)", "number", c.cooldown, (v) => (c.cooldown = v), {
      min: 5,
      max: 3600,
      required: "",
    });
    const access = field(
      row,
      "Who can use it",
      "select",
      c.access,
      (v) => (c.access = v),
    );
    selectOptions(
      access,
      [
        ["everyone", "Everyone"],
        ["moderators", "Mods & you"],
      ],
      c.access,
    );
    const remove = node("button", "remove", "Remove");
    remove.type = "button";
    remove.onclick = () => {
      settings.commands.splice(index, 1);
      dirty = true;
      renderCommands();
    };
    row.append(remove);
    const counters = node("div", "command-counter-controls");
    field(counters, "Track lifetime and stream counts", "checkbox", !!c.counters, (v) => (c.counters = v));
    const totals = node("p", "hint command-counts");
    totals.dataset.command = c.name;
    counters.append(totals);
    row.append(counters);
    const alertOptions = node('div', 'command-alert-controls');
    field(alertOptions, 'Enable command alert', 'checkbox', !!c.alert?.enabled, v => {
      c.alert ||= {enabled:false,template:'{user} used '+c.name,duration:8,color:'#a5b4fc',minBits:0,hideNotification:true};
      c.alert.enabled=v;dirty=true;renderCommands();
    });
    if(c.alert){const details=node('details','optional-alert-settings');details.open=c.alert.enabled;details.append(node('summary','','Alert appearance & media'));renderRule(details, 'command', c.alert, 'Command alert', null, {get command(){return c.name}});alertOptions.append(details)}
    row.append(alertOptions);
    $("command-list").append(row);
  });
  renderCommandCounters();
}
function renderCommandCounters() {
  document.querySelectorAll(".command-counts").forEach((el) => {
    const counts = commandCounters.commands?.[el.dataset.command] || {lifetime:0, stream:0};
    el.textContent = `Lifetime: ${counts.lifetime} · This stream: ${counts.stream}`;
  });
  $("command-counter-state").textContent = commandCounters.error || (!commandCounters.known ? "Waiting for Twitch stream status." : commandCounters.live ? "Live: stream counts reset on the next broadcast." : "Offline: commands increase lifetime counts only.");
}
function renderSettings() {
  const gardenRoot=$('garden-controls');gardenRoot.replaceChildren();
  const gardenDefaults={enabled:true,position:'bottom-center',width:100,size:76,pageSeconds:10,names:true};
  const garden={...gardenDefaults,...settings.garden};
  const setGarden=(key,value)=>{settings.garden={...gardenDefaults,...settings.garden,[key]:value}};
  field(gardenRoot,'Enable chat garden','checkbox',garden.enabled,v=>setGarden('enabled',v));
  field(gardenRoot,'Show chatter names','checkbox',garden.names,v=>setGarden('names',v));
  const gardenPosition=field(gardenRoot,'Garden position','select',garden.position,v=>setGarden('position',v));
  selectOptions(gardenPosition,[['bottom-center','Bottom center'],['bottom-left','Bottom left'],['bottom-right','Bottom right'],['top-center','Top center'],['top-left','Top left'],['top-right','Top right']],garden.position);
  field(gardenRoot,'Garden width (%)','number',garden.width,v=>setGarden('width',v),{min:25,max:100,required:''});
  field(gardenRoot,'Character scale (%)','number',garden.scale||Math.round(garden.size/76*100),v=>setGarden('scale',v),{min:50,max:200,required:''});
  field(gardenRoot,'Seconds per garden page','number',garden.pageSeconds,v=>setGarden('pageSeconds',v),{min:5,max:60,required:''});
  field(gardenRoot,'Jail arrival message','text',garden.jailMessage||'{user} was sent to garden jail for 5 minutes!',v=>setGarden('jailMessage',v),{maxlength:300});
  field(gardenRoot,'Jail extension message','text',garden.jailExtendedMessage||'{user}’s sentence was extended by 5 minutes! Time left: {remaining}.',v=>setGarden('jailExtendedMessage',v),{maxlength:300});
  gardenRoot.append(node('p','hint','Jail messages support {user} and {remaining}. Blank uses the default. Each sentence or extension adds five minutes.'));
  $('preview-garden').onclick=async()=>{try{await api('/api/test/garden','POST');notice('Garden preview sent to OBS for 30 seconds. Open Overview to view it.')}catch(e){notice(e.message,true)}};
  const bounce={enabled:true,size:64,duration:8,max:80,speed:900,style:"mix",burst:48,...settings.emoteBounce};
  const box=$('emote-bounce-settings');box.replaceChildren();
  const set=(key,value)=>{settings.emoteBounce={...bounce,[key]:value};Object.assign(bounce,settings.emoteBounce)};
  field(box,'Enable bouncing emotes','checkbox',bounce.enabled,v=>set('enabled',v));
  for(const [key,label,min,max] of [['size','Emote size (px)',24,128],['duration','Emote lifetime (seconds)',2,20],['max','Maximum emotes on screen',1,200],['speed','Bounce speed (px/second)',40,2400],['burst','Emotes per event burst',1,200]])
    field(box,label,'number',bounce[key],v=>set(key,v),{min,max,step:1,required:''});
  const effects=[['mix','Random effect'],['bounce','Bounce'],['explosion','Explosion'],['rain','Rain'],['fountain','Fountain'],['spiral','Spiral']];
  selectOptions(field(box,'Chat emote effect','select',bounce.style,v=>set('style',v)),effects,bounce.style);
  for (const [key,label] of [['follow','Follows'],['subscription','Subscriptions'],['resub','Resubs'],['gift','Gift subs'],['bits','Cheers'],['raid','Raids'],['redeem','Reward redemptions']]) {
    const value=bounce.events?.[key] ?? 'explosion';
    selectOptions(field(box,label+' emote effect','select',value,v=>set('events',{...bounce.events,[key]:v})),[['off','Off'],...effects],value);
  }
  for (const [style,label] of effects.filter(([style])=>style!=='mix' && style!=='bounce')) {
    const button=node('button','','Preview '+label.toLowerCase());button.type='button';
    button.onclick=async()=>{try{await api('/api/test/emotes?style='+style,'POST');notice('Emote effect sent to OBS.')}catch(e){notice(e.message,true)}};
    box.append(button);
  }
  $('preview-emotes').onclick=async()=>{try{await api('/api/test/emotes','POST');notice('Emote preview sent to OBS using saved settings.')}catch(e){notice(e.message,true)}};

  for (const [id, key] of [
    ["enabled", "enabled"],
    ["sound", "sound"],
    ["ads-enabled", "adsEnabled"],
  ])
    $(id).checked = settings[key];
  for (const [id, key] of [
    ["position", "position"],
    ["ad-position", "adPosition"],
    ["ad-label", "adLabel"],
    ["scale", "scale"],
    ["volume", "volume"],
  ])
    $(id).value = settings[key];
  $("scale-value").textContent = settings.scale + "%";
  $("alert-cards").replaceChildren();
  for (const [k, r] of Object.entries(settings.rules))
    renderRule($("alert-cards"), k, r, labels[k]);
  renderRewards();
  renderBitRules();
  renderSubscriptionTiers();
  renderCommands();
  renderFirstChats();
  renderMediaLibrary();
}
function renderActivity() {
  $("activity-list").replaceChildren();
  if (!history.length) {
    $("activity-list").append(
      node(
        "p",
        "empty",
        "Your next stream moment will appear here. Try an alert to see it in action.",
      ),
    );
    return;
  }
  for (const e of [...history].reverse().slice(0, 30)) {
    const row = node("div", "event-row");
    row.style.setProperty("--event-color", e.color);
    row.append(node("div", "event-icon", icons[e.kind] || "✧"));
    const content = node("div");
    content.append(
      node("strong", "", e.message),
      node(
        "small",
        "",
        (e.test ? "TEST · " : "") +
          new Date(e.at).toLocaleTimeString([], {
            hour: "2-digit",
            minute: "2-digit",
          }),
      ),
    );
    row.append(content);
    $("activity-list").append(row);
  }
}
async function refreshStatus() {
  try {
    const s = await api("/api/status");
    connected = s.status.connected;
    $("connection-pill").textContent = connected
      ? "● Twitch connected"
      : s.authorized
        ? "○ Reconnecting"
        : "○ Not connected";
    $("connection-pill").classList.toggle("online", connected);
    $("account-name").textContent = s.login
      ? "@" + s.login
      : "Connect your channel";
    $("twitch-message").textContent = s.status.message;
    $("bot-status").textContent = s.botMessage || `Connect ${s.botName} to enable chat replies.`;
    $("redirect-uri").textContent = s.redirectUri;
    if (document.activeElement !== $("client-id") && !$("client-id").value)
      $("client-id").value = s.clientId;
    $("client-secret").placeholder = s.hasSecret
      ? "Saved · leave blank to keep"
      : "Enter your Twitch application secret";
    $("subscription-list").replaceChildren();
    const entries = Object.entries(s.status.subscriptions);
    if (!entries.length)
      $("subscription-list").append(
        node("p", "muted", "Connect Twitch to see event status."),
      );
    for (const [k, v] of entries) {
      const row = node("div");
      row.append(
        node(
          "span",
          "",
          k
            .replace("channel.", "")
            .replace(
              "channel_points_custom_reward_redemption.add",
              "channel points",
            ),
        ),
        node("span", v === "enabled" ? "" : "failed", v),
      );
      $("subscription-list").append(row);
    }
  } catch {
    $("connection-pill").textContent = "Local server unavailable";
  }
}
function socket() {
  const ws = new WebSocket(`${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/ws`);
  ws.onopen = () => ($("socket-status").textContent = "● Overlay connected");
  ws.onclose = () => {
    $("socket-status").textContent = "Reconnecting…";
    setTimeout(socket, 2000);
  };
  ws.onerror = () => ws.close();
  ws.onmessage = ({ data }) => {
    const m = JSON.parse(data);
    if (m.type === "snapshot") {
      history = m.data.history || [];
      checkins = m.data.checkins || {};
      commandCounters = m.data.commandCounters || {commands:{}};
      renderCommandCounters();
      renderCheckins();
      renderActivity();
    }
    if (m.type === "rewardGroups") renderRewardGroupStatus(m.data);
    if (m.type === "commandCounters") {
      commandCounters = m.data;
      renderCommandCounters();
    }
    if (m.type === "checkins") {
      checkins = m.data;
      renderCheckins();
    }
    if (m.type === "alert") {
      history.push(m.data);
      history = history.slice(-50);
      renderActivity();
    }
    if (m.type === "settings") {
      if (!dirty) {settings = m.data;renderSettings()}
      rememberMediaSettings(m.data);
    }
  };
}
async function init() {
  const positions = [
    ["top-right", "Top right"],
    ["top-left", "Top left"],
    ["bottom-right", "Bottom right"],
    ["bottom-left", "Bottom left"],
  ];
  selectOptions($("position"), positions, "top-right");
  selectOptions($("ad-position"), positions, "bottom-left");
  const s = await api("/api/state");
  settings = s.settings;
  rememberMediaSettings(s.settings);
  document.addEventListener("media-library-open", renderMediaLibrary);
  await loadMedia();
  $("add-bit-rule").onclick=()=>{settings.bitRules||=[];settings.bitRules.push({amount:100,match:"exact",enabled:true,template:"{user} cheered {bits} bits",duration:8,color:"#67e8f9",minBits:0});dirty=true;renderBitRules()};
  checkins = s.checkins || {};
  commandCounters = s.commandCounters || {commands:{}};
  history = s.history || [];
  renderSettings();
  renderActivity();
  $("overlay-url").textContent = location.origin + "/overlay";
  new ResizeObserver(() => {
    $("preview").style.transform =
      `scale(${$("preview-frame").clientWidth / 1280})`;
  }).observe($("preview-frame"));
  for (const [id, key] of [
    ["enabled", "enabled"],
    ["sound", "sound"],
    ["ads-enabled", "adsEnabled"],
    ["position", "position"],
    ["ad-position", "adPosition"],
    ["ad-label", "adLabel"],
    ["scale", "scale"],
    ["volume", "volume"],
  ])
    $(id).addEventListener("input", () => {
      settings[key] =
        $(id).type === "checkbox"
          ? $(id).checked
          : ["scale", "volume"].includes(key)
            ? Number($(id).value)
            : $(id).value;
      $("scale-value").textContent = settings.scale + "%";
      dirty = true;
    });
  $("settings-form").onsubmit = async (e) => {
    e.preventDefault();
    if (dashboardSaving) return;
    const invalid = [...e.currentTarget.elements].find(el => el.willValidate && !el.checkValidity());
    if (invalid) { dashboardReveal(invalid); invalid.reportValidity(); return; }
    const submitted = JSON.stringify(settings);
    dashboardSaving = true;
    updateSaveState();
    try {
      const saved = await api("/api/settings", "PUT", JSON.parse(submitted));
      rememberMediaSettings(saved);
      dirty = JSON.stringify(settings) !== submitted;
      notice(dirty ? "Saved. Your latest edits still need saving." : "Saved. Your dashboard settings are up to date.");
    } catch (err) {
      notice(err.message, true);
    } finally {
      dashboardSaving = false;
      updateSaveState();
    }
  };
  document.querySelectorAll("[data-test]").forEach(
    (b) =>
      (b.onclick = async () => {
        try {
          await api("/api/test", "POST", { kind: b.dataset.test, text:$("preview-text").value });
          notice(
            dirty
              ? "Test sent using saved settings. Save your changes to preview them."
              : "Test sent to the preview and OBS. Disabled alerts remain hidden.",
          );
        } catch (err) {
          notice(err.message, true);
        }
      }),
  );
  $("clear").onclick = async () => {
    try {
      await api("/api/clear", "POST", {});
      notice("Overlay alerts and countdown cleared.");
    } catch (err) {
      notice(err.message, true);
    }
  };
  $("copy-url").onclick = async () => {
    try {
      const { url } = await api("/api/overlay-url");
      const link = new URL(url, location.origin).href;
      $("overlay-url").textContent = link;
      await navigator.clipboard.writeText(link);
      notice("OBS browser source URL copied.");
    } catch {
      notice("Copy the URL shown below the preview.");
    }
  };
  $("add-command").onclick = () => {
    let n = 1;
    while (settings.commands.some((c) => c.name === `!command${n}`)) n++;
    settings.commands.push({
      name: `!command${n}`,
      reply: "Hey {user}!",
      enabled: true,
      cooldown: 15,
      access: "everyone",
    });
    dirty = true;
    renderCommands();
  };
  $('add-first-chat').onclick=()=>{
    settings.firstChats||=[];
    settings.firstChats.push({login:'',enabled:true,messageEnabled:false,message:'Welcome in, {user}!',alert:{enabled:false,template:'Welcome in, {user}!',duration:8,color:'#a5b4fc',minBits:0}});
    dirty=true;renderFirstChats();
  };
  $("load-rewards").onclick = async () => {
    try {
      const { data } = await api("/api/twitch/rewards");
      $("reward-picker").replaceChildren();
      if (!data?.length) {
        notice(
          "No custom rewards found. Create one in Manage rewards below.",
        );
        return;
      }
      const select = node("select");
      select.setAttribute("aria-label", "Twitch reward");
      selectOptions(
        select,
        data.map((r) => [r.id, `${r.title} · ${r.cost} points`]),
        data[0].id,
      );
      const add = node("button", "", "Add override");
      add.type = "button";
      add.onclick = () => {
        const reward = data.find((r) => r.id === select.value);
        if (settings.rewards.some((r) => r.id === reward.id)) {
          notice("That reward already has an override.");
          return;
        }
        settings.rewards.push({
          ...structuredClone(settings.rules.redeem),
          id: reward.id,
          title: reward.title,
        });
        dirty = true;
        renderRewards();
      };
      $("reward-picker").append(select, add);
    } catch (err) {
      notice("Could not load rewards. " + err.message, true);
    }
  };
  $("app-form").onsubmit = async (e) => {
    e.preventDefault();
    try {
      await api("/api/twitch/app", "POST", {
        clientId: $("client-id").value,
        clientSecret: $("client-secret").value,
      });
      $("client-secret").value = "";
      notice(
        "Application saved. Connect the configured streamer for channel features and the configured bot for chat replies.",
      );
      refreshStatus();
    } catch (err) {
      notice(err.message, true);
    }
  };
  $("disconnect").onclick = async () => {
    try {
      await api("/api/twitch/disconnect", "POST", {});
      refreshStatus();
      notice(
        "Disconnected locally. App permissions can also be revoked in Twitch settings.",
      );
    } catch (err) {
      notice(err.message, true);
    }
  };
  await refreshStatus();
  socket();
  setInterval(refreshStatus, 5000);
  const params = new URLSearchParams(location.search);
  if (params.has("error"))
    notice(
      "Twitch authorization did not finish. Use the configured streamer for the channel or the configured bot for chat; check the application and redirect URL.",
      true,
    );
  if (params.has("connected"))
    notice("Twitch account connected. Event subscriptions are starting.");
  if (location.search) window.history.replaceState({}, "", location.pathname + location.hash);
}
window.addEventListener("beforeunload", (e) => {
  if (dirty) {
    e.preventDefault();
    e.returnValue = "";
  }
});
init().catch((err) =>
  notice("Could not load Streamdesk: " + err.message, true),
);
