// Read-only verification of the deployed dashboard; never sends preview events.
const { chromium } = require('playwright');
const fs = require('node:fs');
const {show}=require('./dashboard-navigation.cjs');
const assert = require('node:assert/strict');
let stage = "startup";
(async () => {
  const login = JSON.parse(fs.readFileSync('data/dashboard-login.json', 'utf8'));
  const browser = await chromium.launch({
    executablePath: '/usr/bin/google-chrome-stable', headless: true,
    args: ['--no-sandbox', '--disable-dev-shm-usage', '--host-resolver-rules=MAP phatstream.phat.wtf 10.80.0.85'],
  });
  try {
    const context = await browser.newContext({httpCredentials: login});
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    stage = "authenticated dashboard";
    const dashboard = await page.goto('https://phatstream.phat.wtf/');
    assert.equal(dashboard.status(), 200);
    assert.equal((await dashboard.allHeaders())['x-clacks-overhead'], 'GNU Terry Pratchett');
    stage = 'dashboard rendering';
    await page.waitForSelector('.alert-card',{state:'attached'});
    assert.match(await page.locator('#builtin-commands').textContent(), /!commands.*lists all enabled commands/);
    assert.match(await page.locator('#builtin-commands').textContent(), /!deathstats.*MTD\/YTD/);
    stage = 'command alert and notification controls';
    await show(page,'first-chats');
    assert.equal(await page.getByRole('heading', {name:'First-chat greetings', exact:true}).count(), 1);
    assert.equal(await page.getByRole('button', {name:'+ Add user', exact:true}).count(), 1);
    assert.equal(await page.locator('#alert-cards .alert-card').first().getByLabel('Show notification', {exact:true}).count(), 1);
    const commands = page.locator('.command-row');
    for (let i = 0; i < await commands.count(); i++) {
      assert.equal(await commands.nth(i).getByLabel('Enable command alert', {exact:true}).count(), 1);
    }
    stage = 'redeem media controls';
    await show(page,'reward-alerts');
    const redeem = page.locator('#reward-list .reward-card').first();
    if (await redeem.count()) {
      await redeem.getByText('Video & sound', {exact:true}).click();
      assert.equal(await redeem.getByLabel('Video position').count(), 1, 'video position');
      assert.equal(await redeem.getByLabel('Video size (%)', {exact:true}).count(), 1, 'video size');
      assert.equal(await redeem.getByLabel('Playback timing').count(), 1, 'playback timing');
    }
    stage = 'emote bounce controls';
    await show(page,'emote-settings');
    for (const label of ['Enable bouncing emotes','Emote size (px)','Emote lifetime (seconds)','Maximum emotes on screen','Bounce speed (px/second)']) {
      assert.equal(await page.getByLabel(label, {exact:true}).count(), 1);
    }
    for (const label of ['Chat emote effect', 'Raids emote effect', 'Follows emote effect']) {
      assert.equal(await page.getByLabel(new RegExp('^' + label)).count(), 1);
    }
    assert.equal(await page.getByLabel('Bounce speed (px/second)', {exact:true}).getAttribute('max'), '2400');
    assert.equal(await page.getByLabel('Maximum emotes on screen', {exact:true}).getAttribute('max'), '200');
    assert.equal(await page.getByRole('button', {name:'Preview explosion', exact:true}).count(), 1);
    stage = 'chat garden controls';
    await show(page,'garden-settings');
    assert.equal(await page.getByLabel('Garden width (%)', {exact:true}).count(), 1);
    assert.equal(await page.getByRole('button', {name:'Preview saved garden', exact:true}).count(), 1);
    assert.equal(await page.getByLabel('Character scale (%)', {exact:true}).count(),1);
    assert.match(await page.locator('#builtin-commands').textContent(),/!rejoin/);
    await page.locator('.legend-editor[data-login="kiwibern27"]').waitFor();
    assert.equal(await page.locator('#garden-legends').getByRole('button',{name:'Add member',exact:true}).count(),1);
    await page.waitForFunction(()=>{const n=document.querySelector('.legend-editor[data-login="kiwibern27"] img');return n&&n.complete&&n.naturalWidth>0});
    await page.screenshot({path:'/tmp/streamdesk-legends-deployed.png',fullPage:true});
    stage = 'dashboard WebSocket';
    await page.waitForFunction(() => document.querySelector('#socket-status').textContent.includes('Overlay connected'));
    await show(page,'connection');
    assert.equal(await page.getByRole('link', {name:'Connect phatanon', exact:true}).count(), 1);
    assert.equal(await page.getByRole('link', {name:'Connect phatbotslim', exact:true}).count(), 0);
    const status = await page.evaluate(async () => (await fetch('/api/status')).json());
    assert.equal(await page.getByRole('link', {name:'Connect PhatBotSlim', exact:true}).count(), 1);
    assert.equal(status.botEnabled, true);
    assert.equal(status.chatSender, 'phatbotslim');
    assert.match(await page.locator('#bot-status').textContent(), /PhatBotSlim/);
    const overlay = await context.newPage();
    stage = 'authenticated overlay';
    const overlayResponse = await overlay.goto('https://phatstream.phat.wtf/overlay');
    assert.equal(overlayResponse.status(), 200);
    stage = 'overlay media assets';
    assert(await overlay.evaluate(() => typeof playMedia === 'function' && playMedia.toString().includes('--media-size')));
    assert(await overlay.evaluate(() => next.toString().includes('e.hideNotification')));
    stage = 'overlay WebSocket';
    await overlay.waitForFunction(() => socket && socket.readyState === WebSocket.OPEN);

    // OBS has its own browser session and no dashboard HTTP credentials.
    const link = await page.evaluate(async () => (await (await fetch('/api/overlay-url')).json()).url);
    const obsContext = await browser.newContext({ignoreHTTPSErrors: true});
    const obsPage = await obsContext.newPage();
    assert.equal((await obsPage.goto(new URL(link, 'https://phatstream.phat.wtf').href)).status(), 200);
    assert.equal(new URL(obsPage.url()).search, '');
    await obsPage.waitForFunction(() => socket && socket.readyState === WebSocket.OPEN && settings?.enabled !== undefined);
    assert.equal((await obsContext.request.get('https://phatstream.phat.wtf' + '/api/state')).status(), 401);
    assert.equal((await obsContext.request.get('https://phatstream.phat.wtf' + '/api/overlay-url')).status(), 401);
    await obsPage.reload();
    await obsPage.waitForFunction(() => socket && socket.readyState === WebSocket.OPEN && settings?.enabled !== undefined);
    stage = 'OBS check-in punch cards';
    assert.equal(await obsPage.locator('#checkin-card').count(), 1);
    for (let punch = 1; punch <= 10; punch++) {
      const response = await obsContext.request.get(`https://phatstream.phat.wtf/static/checkins/punch-${punch}.gif`);
      assert.equal(response.status(), 200);
      assert.equal(response.headers()['content-type'], 'image/gif');
      assert.deepEqual(await response.body(), fs.readFileSync(`web/checkins/punch-${punch}.gif`));
    }
    // Exercise only this private browser tab; never emit a production preview event.
    await obsPage.evaluate(() => {
      queue = []; active = false; stopMedia(); clearTimeout(timer);
      settings = {...settings, enabled:true, sound:false};
      queue.push({id:'deployment-checkin', kind:'redeem', user:'Verification', message:'Check in', detail:'', color:'#ed408f', duration:10, at:new Date(Date.now()+offset).toISOString(), checkinPunch:10});
      next();
    });
    await obsPage.waitForFunction(() => { const card=document.getElementById('checkin-card'); return !card.hidden && card.complete && card.naturalWidth===600; });
    await obsPage.evaluate(() => {stopMedia(); clearTimeout(timer); queue=[]; active=false; document.getElementById('alert').hidden=true;});
    assert.equal(await obsPage.locator('#checkin-card').isVisible(), false);
    stage = 'OBS chat garden';
    assert.equal((await obsContext.request.get('https://phatstream.phat.wtf/static/garden.js')).status(), 200);
    assert(await obsPage.evaluate(() => typeof chatGarden.update === 'function'));
    await obsPage.evaluate(()=>{
      chatGarden.configure({...settings.garden,enabled:true,scale:100,names:true},true);
      chatGarden.update({expiresAt:new Date(Date.now()+offset+30000).toISOString(),plants:[
       {id:'verify-chat',name:'Chat',tier:'chat',character:'strawberry'},
       {id:'verify-follow',name:'Follower',tier:'follower',character:'cucumber',vip:true},
       {id:'verify-sub',name:'Subscriber',tier:'sub',character:'carrot',moderator:true},
       {id:'verify-legend',name:'KiwiBern27',tier:'legend',character:'kiwi',moderator:true,vip:true}
      ]},offset,true);
    });
    await obsPage.waitForFunction(()=>document.querySelectorAll('.garden-member').length===4&&[...document.querySelectorAll('.garden-sprite img')].every(i=>i.complete&&i.naturalWidth));
    assert.deepEqual(await obsPage.locator('.garden-member').evaluateAll(ns=>ns.map(n=>parseInt(n.style.width))),[48,57,72,99]);
    assert.equal(await obsPage.locator('.garden-mallet').count(),1);assert.equal(await obsPage.locator('.garden-wings').count(),1);
    assert.equal(await obsPage.locator('[data-tier=legend] img').count(),1);assert.equal(await obsPage.locator('.garden-ground code').count(),6);
    await obsPage.screenshot({path:'/tmp/streamdesk-garden-live-deployed.png'});
    await obsPage.evaluate(()=>chatGarden.clearPreview());
    stage = 'OBS emote bounce';
    assert.equal((await obsContext.request.get('https://phatstream.phat.wtf/static/emote-bounce.js')).status(), 200);
    assert(await obsPage.evaluate(() => settings.emoteBounce && typeof emoteBounce.burst === 'function'));
    // Local to this verification tab: no broadcast, chat message, or saved change.
    await obsPage.evaluate(() => {
      emoteBounce.configure({...settings.emoteBounce, enabled:true}, true);
      emoteBounce.burst({at:new Date(Date.now()+offset).toISOString(),items:[['https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0']]},offset);
    });
    await obsPage.waitForFunction(() => [...document.querySelectorAll('.bouncing-emote img')].some(img => img.naturalWidth > 0));
    stage = 'new OBS emote effects';
    for (const style of ['explosion', 'rain', 'fountain', 'spiral']) {
      await obsPage.evaluate(style => {
        emoteBounce.configure({enabled:true,size:64,duration:8,max:80,speed:2400}, true);
        emoteBounce.burst({style, at:new Date(Date.now()+offset).toISOString(),items:Array.from({length:48},()=>['https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0'])},offset);
      }, style);
      assert.equal(await obsPage.locator('.bouncing-emote').count(), 48);
      assert.equal(await obsPage.locator('.bouncing-emote').first().getAttribute('data-effect'), style);
    }
    await obsContext.close();

    const live = await context.newPage();
    live.on('pageerror', error => errors.push(error.message));
    stage = 'live control center';
    assert.equal((await live.goto('https://phatstream.phat.wtf/live')).status(), 200);
    await live.waitForFunction(() => document.querySelector('#feed-status').textContent === 'Connected');
    for (const name of ['OBS scenes', 'Ad breaks', 'Chat', 'Point redemptions']) {
      assert.equal(await live.getByRole('heading', {name, exact:true}).count(), 1);
    }

    stage = 'widescreen live layout';
    for (const size of [{width:1920,height:1080},{width:1440,height:900},{width:1366,height:768}]) {
      await live.setViewportSize(size);
      assert(await live.evaluate(() => {
        const selectors = ['.scenes-panel','.ads-panel','.chat-panel','.redemption-panel','.prediction-panel','#run-ad','#scene-buttons'];
        return selectors.every(selector => {
          const box = document.querySelector(selector).getBoundingClientRect();
          return box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth;
        }) && document.documentElement.scrollHeight <= innerHeight && document.documentElement.scrollWidth <= innerWidth;
      }));
    }
    assert.deepEqual(errors, []);
    console.log('Deployment browser check passed: trusted TLS, authenticated dashboard and overlay, secure live WebSockets, PhatAnon channel and PhatBotSlim chat controls, live control center, bouncing emote controls and OBS image rendering, all ten check-in GIFs and playback, Clacks headers. No stream events or settings changed.');
  } finally { await browser.close(); }
})().catch((error) => { if(stage === 'redeem media controls' || stage === 'OBS check-in punch cards') console.error(error.message.slice(0, 300)); console.error('Deployment browser check failed at ' + stage + '; no credentials displayed.'); process.exit(1); });
