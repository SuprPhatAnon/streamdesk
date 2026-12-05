"use strict";
let prediction=null;
let settings,
  ad,
  offset = 0,
  queue = [],
  active = false,
  timer,
  socket;
const seen = new Set(),
  $ = (id) => document.getElementById(id);
const names = {
 firstchat: "Welcome in",
 command: "Chat command",
 raid: "Incoming raid",
  follow: "New follower",
  bits: "Bits",
  subscription: "New subscriber",
  gift: "Gift subscriptions",
  resub: "Welcome back",
  redeem: "Channel points",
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
let warningTimer,warningGeneration=0;
function stopAdWarning(){warningGeneration++;clearTimeout(warningTimer);const el=$("ad-warning-audio");el.onended=null;el.onerror=null;el.pause();el.removeAttribute("src");el.load();}
function playAdWarning(w){
 if(!settings?.enabled||seen.has(w.id)||Date.now()+offset>=Date.parse(w.expiresAt))return;
 seen.add(w.id);if(seen.size>500)seen.delete(seen.values().next().value);
 stopAdWarning();const generation=warningGeneration,el=$("ad-warning-audio");
 el.volume=settings.volume/100;el.muted=settings.volume===0;
 const stop=()=>{if(generation===warningGeneration)stopAdWarning()};
 el.onended=stop;el.onerror=stop;
 el.src="/tts/"+encodeURIComponent(w.id);
 warningTimer=setTimeout(stop,20000);
 el.play().catch(stop);
}
function apply(s) {
  settings = s;
  chatGarden.configure(s.garden,s.enabled);
  emoteBounce.configure(s.emoteBounce, s.enabled);
  $("alert").className = "widget " + s.position;
  $("alert").style.transform = `scale(${s.scale / 100})`;
  $("ad").className = "widget " + s.adPosition;
  $("ad-label").textContent = s.adLabel;
  if (!s.enabled) {
    queue = [];
    stopAdWarning();
    stopMedia();
    clearTimeout(timer);
    $("alert").hidden = true;
    active = false;
  }
  mediaVolume();
  $("ad-warning-audio").volume=s.volume/100; $("ad-warning-audio").muted=s.volume===0;
  updateAd();
}
let currentMedia=null,currentSpeech=null,mediaGeneration=0,speechLoadTimer,alertHardTimer,mediaLoadTimers=[];
function stopMedia(){
 $("checkin-card").hidden=true;$("checkin-card").removeAttribute("src");
 for(const timeout of mediaLoadTimers)clearTimeout(timeout);mediaLoadTimers=[];
 mediaGeneration++;currentMedia=null;currentSpeech=null;clearTimeout(speechLoadTimer);clearTimeout(alertHardTimer);
 for(const id of ["alert-video","alert-audio","alert-speech"]){const el=$(id);el.onended=null;el.onerror=null;el.onplaying=null;el.pause();el.removeAttribute("src");el.load();el.hidden=true}
}
function mediaVolume(){
 if(currentMedia){const volume=(settings.volume/100)*(currentMedia.volume/100);$("alert-video").volume=volume;$("alert-audio").volume=volume;$("alert-video").muted=!!currentMedia.muteVideo||volume===0;$("alert-audio").muted=volume===0}
 if(currentSpeech){const volume=(settings.volume/100)*(currentSpeech.volume/100);$("alert-speech").volume=volume;$("alert-speech").muted=volume===0}
}
function playMedia(media,done){
 stopMedia();
 const state={pending:0,ended:false};
 if(!media)return state;
 currentMedia=media;const generation=mediaGeneration;mediaVolume();
 const video=$('alert-video');
 video.dataset.position=media.position||'bottom-right';
 video.style.setProperty('--media-size',`${media.size||30}vw`);
 video.style.setProperty('--media-height',`${media.size||30}vh`);
 for(const [key,id] of [['video','alert-video'],['audio','alert-audio']]){
  const file=media[key];
  if(!file||! /^[a-f0-9]{64}-[a-zA-Z0-9_-]{1,60}\.(mp4|webm|mp3|wav|ogg)$/.test(file))continue;
  state.pending++;
  const el=$(id);let finished=false,loadTimer;
  const finish=(ended=false)=>{
   if(finished||generation!==mediaGeneration)return;
   finished=true;clearTimeout(loadTimer);el.hidden=true;
   if(!ended)el.pause();
   state.pending--;state.ended ||= ended;
   done();
  };
  el.onended=()=>finish(true);el.onerror=()=>finish();
  el.onplaying=()=>clearTimeout(loadTimer);
  loadTimer=setTimeout(()=>finish(),16000);mediaLoadTimers.push(loadTimer);
  el.src='/media/'+encodeURIComponent(file);el.hidden=false;
  el.play().catch(()=>finish());
 }
 return state;
}
function playSpeech(e,done){
 const el=$("alert-speech"),generation=mediaGeneration;currentSpeech=e.speech;mediaVolume();
 let finished=false;
 const finish=()=>{if(finished||generation!==mediaGeneration)return;finished=true;clearTimeout(speechLoadTimer);done()};
 const fail=()=>{if(generation!==mediaGeneration)return;el.pause();el.removeAttribute("src");el.load();finish()};
 el.onended=finish;el.onerror=fail;
 el.onplaying=()=>{if(generation===mediaGeneration)clearTimeout(speechLoadTimer)};
 speechLoadTimer=setTimeout(fail,16000);
 el.src="/tts/"+encodeURIComponent(e.id);
 el.play().catch(fail);
}
function chime() {
  if (!settings.sound || settings.volume === 0) return;
  try {
    const ctx = new AudioContext();
    const oscillator = ctx.createOscillator(),
      gain = ctx.createGain();
    oscillator.type = "sine";
    oscillator.frequency.setValueAtTime(660, ctx.currentTime);
    oscillator.frequency.setValueAtTime(880, ctx.currentTime + 0.1);
    gain.gain.setValueAtTime((settings.volume / 100) * 0.15, ctx.currentTime);
    gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.45);
    oscillator.connect(gain);
    gain.connect(ctx.destination);
    oscillator.start();
    oscillator.stop(ctx.currentTime + 0.45);
    oscillator.onended = () => ctx.close();
  } catch {}
}
function next() {
  if (active || !queue.length || !settings?.enabled) return;
  const e = queue.shift();
  if (Date.now() + offset - Date.parse(e.at) > 120000) {
    next();
    return;
  }
  active = true;
  const el = $("alert");
  $("alert-icon").textContent = icons[e.kind] || "✧";
  $("alert-kind").textContent =
    (e.test ? "TEST · " : "") + (names[e.kind] || e.kind);
  $("alert-message").textContent = e.message;
  $("alert-detail").textContent = e.detail;
  el.style.setProperty("--accent", e.color);
  el.style.setProperty("--duration", `${e.duration}s`);
  el.hidden = true;
  void el.offsetWidth;
  el.hidden = !!e.hideNotification;
  const auto=(e.media?.timing||(e.kind==='redeem'?'media':'fixed'))==='media';
  let durationDone=false,speechDone=!e.speech;
  const mediaState=playMedia(e.speech && e.media ? {...e.media,audio:"",muteVideo:true} : e.media,()=>finish());
  if(Number.isInteger(e.checkinPunch)&&e.checkinPunch>=1&&e.checkinPunch<=10){
    const card=$("checkin-card");
    card.alt=`${e.user || "Viewer"}: ${e.checkinPunch} of 10 beets punched`;
    card.src=`/static/checkins/punch-${e.checkinPunch}.gif?alert=${encodeURIComponent(e.id)}`;
    card.hidden=false;
  }
  const generation=mediaGeneration;
  // A naturally completed track determines timing; all failures use the fallback duration.
  const finish=(force=false)=>{
    const playbackDone=auto && mediaState.ended ? mediaState.pending===0 : durationDone && (!auto||mediaState.pending===0);
    if(generation!==mediaGeneration||(!force&&(!playbackDone||!speechDone)))return;
    clearTimeout(timer);el.hidden=true;stopMedia();active=false;timer=setTimeout(next,350);
  };
  $('alert-progress').hidden=auto && mediaState.pending>0;
  timer=setTimeout(()=>{durationDone=true;finish()},e.duration*1000);
  alertHardTimer=setTimeout(()=>finish(true),120000);
  if(e.speech)playSpeech(e,()=>{speechDone=true;finish()});
  else if(!e.media?.audio && (!e.media?.video || e.media.muteVideo))chime();
}
function updateAd() {
  if (!settings) return;
  const remain = ad
    ? Math.max(
        0,
        Math.ceil((Date.parse(ad.endsAt) - Date.now() - offset) / 1000),
      )
    : 0;
  $("ad").hidden = !settings.adsEnabled || !remain;
  if (remain) {
    $("ad-label").textContent = (ad.test ? "TEST · " : "") + settings.adLabel;
    $("ad-time").textContent =
      `${Math.floor(remain / 60)}:${String(remain % 60).padStart(2, "0")}`;
    $("ad-progress").style.width =
      `${Math.min(100, (remain / ad.duration) * 100)}%`;
  }
}
function connect() {
  socket = new WebSocket(
    `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/overlay/ws`,
  );
  socket.onmessage = ({ data }) => {
    const m = JSON.parse(data);
    if (m.type === "snapshot") {
      offset = Date.parse(m.data.serverTime) - Date.now();
      prediction=m.data.prediction||null;
      ad = m.data.ad;
      apply(m.data.settings);
      chatGarden.update(m.data.garden,offset);
      numberGame.update(m.data.numberGame,offset);
    }
    if (m.type === "numberGame") numberGame.update(m.data,offset);
    if (m.type === "prediction") prediction=m.data;
    if (m.type === "settings") apply(m.data);
    if (m.type === "garden") chatGarden.update(m.data,offset);
    if (m.type === "gardenPreview") chatGarden.update(m.data,offset,true);
    if (m.type === "ad") {
      ad = m.data;
      updateAd();
    }
    if (m.type === "adWarning") playAdWarning(m.data);
    if (m.type === "emoteBurst") emoteBounce.burst(m.data, offset);
    if (m.type === "emoteClear") emoteBounce.clear();
    if (m.type === "clear") {
      chatGarden.clearPreview();
      emoteBounce.clear();
      stopAdWarning();
      stopMedia();
      queue = [];
      active = false;
      clearTimeout(timer);
      $("alert").hidden = true;
      ad = null;
      updateAd();
    }
    if (m.type === "alert" && !seen.has(m.data.id)) {
      seen.add(m.data.id);
      if (seen.size > 500) seen.delete(seen.values().next().value);
      if (queue.length < 30) queue.push(m.data);
      next();
    }
  };
  socket.onclose = () => setTimeout(connect, 2000);
  socket.onerror = () => socket.close();
}
setInterval(updateAd, 200);
connect();

setInterval(()=>{const root=$("prediction-overlay");root.hidden=!predictionView.visible(prediction,Date.now()+offset);predictionView.render(root,prediction,Date.now()+offset)},250);
