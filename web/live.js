"use strict";
const $ = id => document.getElementById(id);
let control = {obs:{},ads:{},chat:[],redemptions:[]}, stream = {}, offset = 0, switching = false, runningAd = false;
function element(tag,text) { const node=document.createElement(tag);if(text!==undefined)node.textContent=text;return node; }
function notify(text,error=false) { const el=$("live-notice");el.hidden=false;el.textContent=text;el.classList.toggle("error",error); }
async function api(path,method="GET",body) { const r=await fetch(path,{method,headers:{"Content-Type":"application/json","X-Streamdesk":"1"},body:body===undefined?undefined:JSON.stringify(body)});if(!r.ok)throw new Error(await r.text());return r.json(); }
function applySnapshot(s) {control=s.control||control;stream=s.commandCounters||{};offset=Date.parse(s.serverTime)-Date.now();renderOBS();renderChat();renderRedemptions();renderTimers();const config=control.obsConfig||{};if(document.activeElement!==$("obs-url"))$("obs-url").value=config.url||"ws://10.1.0.252:4455";$("obs-password").placeholder=config.hasPassword?"Saved · leave blank to keep":"OBS WebSocket password";}
function renderOBS() {
 const obs=control.obs||{};$("obs-status").textContent=obs.connected?"Connected":"Offline";$("current-scene").textContent=obs.connected?`On air: ${obs.current}`:(obs.error||"Connect OBS to switch scenes.");
 const signature=JSON.stringify([obs.connected,obs.current,obs.scenes,switching]);if($("scene-buttons").dataset.state===signature)return;$("scene-buttons").dataset.state=signature;$("scene-buttons").replaceChildren();
 for(const name of obs.scenes||[]) {const button=element("button",name);button.type="button";button.setAttribute("aria-pressed",String(name===obs.current));button.disabled=!obs.connected||switching||name===obs.current;button.onclick=async()=>{switching=true;renderOBS();try{control.obs=await api("/api/obs/scene","POST",{name});notify(`Scene switched to ${name}.`);}catch(e){notify(e.message,true);}finally{switching=false;renderOBS();}};$("scene-buttons").append(button);}
}
function secondsUntil(value){const t=Date.parse(value);return Number.isFinite(t)?Math.max(0,Math.ceil((t-Date.now()-offset)/1000)):0;}
function clock(seconds){return `${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,"0")}`;}
function renderTimers(){
 if(typeof renderPredictions==="function")renderPredictions();
 const mode=control.chatMode||{};
 $("chat-mode-status").textContent=mode.error || (!mode.known?"Automatic chat mode: checking stream…":mode.live?(mode.applied?"Normal chat · automatic":"Restoring normal chat…"):mode.applied?"Emote-only · stream offline":`Emote-only in ${clock(secondsUntil(new Date(Date.parse(mode.offlineAt)+60000).toISOString()))}`);
 const ads=control.ads||{},active=secondsUntil(ads.activeUntil),next=secondsUntil(ads.nextAt),cooldown=secondsUntil(ads.availableAt);
 $("live-status").textContent=!stream.known?"Checking stream…":stream.live?"● LIVE":"○ Offline";$("live-status").classList.toggle("online",!!stream.live);
 $("ad-state").textContent=active?"Ad running":next?"Scheduled":"No ad scheduled";$("ad-clock-label").textContent=active?"Ad time remaining":"Next scheduled ad";$("ad-clock").textContent=active?clock(active):next?clock(next):"—";
 $("ad-detail").textContent=active?"The current ad break is in progress.":next?`${ads.duration||""} second break scheduled by Twitch.`:stream.live?"Twitch has no upcoming ad scheduled.":"Ad controls become available when the channel is live.";
 $("ad-cooldown").textContent=cooldown?`Another manual ad is available in ${clock(cooldown)}.`:"";
 const stale=ads.updatedAt && Date.now()+offset-Date.parse(ads.updatedAt)>90000;
 $("ad-error").textContent=ads.error||(stale?"Schedule is stale; waiting for Twitch refresh.":"");
 $("run-ad").disabled=runningAd||!stream.known||!stream.live||!!active||!!cooldown;
 $("run-ad").textContent=runningAd?"Requesting ad…":`Run ${$("ad-duration").value}-second ad now`;
}
function chatMessage(text,fragments) {
 const p=element("p");let stack=null;
 const appendImage=(token,url,provider,zeroWidth=false)=>{
  const img=element("img");img.className="chat-emote";img.alt=token;img.title=token+" · "+provider;img.src=url;img.referrerPolicy="no-referrer";img.decoding="async";
  img.onerror=()=>{img.replaceWith(document.createTextNode(token));};
  if(zeroWidth&&stack){img.classList.add("emote-modifier");stack.append(img)}
  else{stack=element("span");stack.className="emote-stack";stack.append(img);p.append(stack)}
 };
 const appendText=text=>{
  for(const token of text.split(/(\s+)/u)){
   const emote=Object.hasOwn(control.emotes||{},token)?control.emotes[token]:null;
   if(emote&&/^https:\/\/(cdn\.betterttv\.net|cdn\.7tv\.app)\/emote\/[A-Za-z0-9_-]+\/(2x|2x\.webp)$/.test(emote.url))appendImage(token,emote.url,emote.provider,emote.zeroWidth);
   else{p.append(document.createTextNode(token));if(token.trim())stack=null}
  }
 };
 if(Array.isArray(fragments)&&fragments.length&&fragments.every(f=>typeof f.text==="string")&&fragments.map(f=>f.text).join("")===text){
  for(const f of fragments){
   if(typeof f.url==="string"&&/^https:\/\/static-cdn\.jtvnw\.net\/emoticons\/v2\/[A-Za-z0-9_-]{1,64}\/(static|animated)\/dark\/2\.0$/.test(f.url))appendImage(f.text,f.url,"Twitch");
   else appendText(f.text);
  }
 }else appendText(text);
 return p;
}
function renderChat(){const box=$("live-chat"),bottom=box.scrollHeight-box.scrollTop-box.clientHeight<70;box.replaceChildren();const entries=control.chat||[];if(!entries.length)box.append(element("p","Waiting for chat messages…"));for(const entry of entries){const row=element("div");row.className="feed-entry";row.append(element("time",new Date(entry.at).toLocaleTimeString()),element("strong",entry.user),chatMessage(entry.text,entry.fragments));box.append(row);}if(bottom)box.scrollTop=box.scrollHeight;}
function renderRedemptions(){const box=$("live-redemptions");box.replaceChildren();const entries=control.redemptions||[];if(!entries.length)box.append(element("p","No recent point redemptions."));for(const entry of [...entries].reverse()){const row=element("div");row.className="feed-entry";row.append(element("time",new Date(entry.at).toLocaleTimeString()),element("strong",entry.user),element("p",entry.reward),element("small",`${entry.cost} points · ${entry.status}`));if(entry.input)row.append(element("p",entry.input));box.append(row);}}
function connect(){const ws=new WebSocket(`${location.protocol==="https:"?"wss":"ws"}://${location.host}/ws`);ws.onopen=()=>$("feed-status").textContent="Connected";ws.onclose=()=>{$("feed-status").textContent="Reconnecting…";setTimeout(connect,2000)};ws.onerror=()=>ws.close();ws.onmessage=({data})=>{const m=JSON.parse(data);if(m.type==="alert"&&m.data.kind==="raid")notify(m.data.message);if(m.type==="snapshot")applySnapshot(m.data);if(m.type==="predictionStatus"){control.prediction=m.data;renderPredictions()}if(m.type==="chatMode"){control.chatMode=m.data;renderTimers()}if(m.type==="emotes"){control.emotes=m.data;renderChat()}if(m.type==="obs"){control.obs=m.data;renderOBS()}if(m.type==="ads"){control.ads=m.data;renderTimers()}if(m.type==="commandCounters"){stream=m.data;renderTimers()}if(m.type==="chat"){control.chat=[...(control.chat||[]),m.data].slice(-200);renderChat()}if(m.type==="chatHistory"){control.chat=m.data;renderChat()}if(m.type==="redemptions"){control.redemptions=m.data;renderRedemptions()}};}
$("obs-form").onsubmit=async event=>{event.preventDefault();const button=event.submitter;button.disabled=true;try{await api("/api/obs","PUT",{url:$("obs-url").value.trim(),password:$("obs-password").value});$("obs-password").value="";applySnapshot(await api("/api/state"));notify(control.obs.connected?"OBS connected.":"OBS configuration saved. "+(control.obs.error||"Waiting for OBS."),!control.obs.connected);}catch(e){notify(e.message,true)}finally{button.disabled=false}};
$("ad-form").onsubmit=async event=>{event.preventDefault();if($("run-ad").disabled)return;runningAd=true;renderTimers();try{control.ads=await api("/api/ads/start","POST",{duration:Number($("ad-duration").value)});notify("Twitch accepted the ad request.");}catch(e){notify(e.message,true);}finally{runningAd=false;renderTimers()}};
$("ad-duration").onchange=renderTimers;
api("/api/state").then(s=>{applySnapshot(s);connect();setInterval(renderTimers,250)}).catch(e=>notify(e.message,true));
