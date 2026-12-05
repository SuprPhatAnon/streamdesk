const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const {show,routes}=require('./dashboard-navigation.cjs');
const base=process.env.STREAMDESK_TEST_URL||'http://127.0.0.1:8096';
let stage='startup';const watchdog=setTimeout(()=>{console.error('Browser stalled at '+stage);process.exit(1)},180000);
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',headless:true,args:['--no-sandbox','--disable-dev-shm-usage']});
 try {
 const context=await browser.newContext({viewport:{width:1512,height:1200},ignoreHTTPSErrors:true,...(process.env.STREAMDESK_TEST_PASSWORD_FILE?{httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))}}: {})});
 const page=await context.newPage(),errors=[];page.setDefaultTimeout(10000);page.setDefaultNavigationTimeout(10000);page.on('pageerror',e=>errors.push(e.message));
 const identity=await(await page.request.get(base+'/api/status')).json();
 stage='initial load';await page.goto(base);await page.waitForFunction(()=>!!settings);
 const save=async()=>{await page.getByRole('button',{name:'Save all changes',exact:true}).click();await page.waitForFunction(()=>!dirty&&!dashboardSaving)};
 const clear=async()=>{await page.request.post(base+'/api/clear',{headers:{'X-Streamdesk':'1'}});await overlay.locator('#alert').waitFor({state:'hidden'})};
 const overlay=await context.newPage();overlay.on('pageerror',e=>errors.push(e.message));await overlay.goto(base+'/overlay');await overlay.waitForFunction(()=>socket?.readyState===WebSocket.OPEN);

 assert.equal(await page.locator('.dashboard-panel:visible').count(),1);
 await page.waitForFunction(()=>Math.abs(document.querySelector('#preview').getBoundingClientRect().width-document.querySelector('#preview-frame').clientWidth)<2);
 await page.getByRole('button',{name:'Follow',exact:true}).click();await overlay.locator('#alert').waitFor({state:'visible'});assert.match(await overlay.locator('#alert-message').textContent(),/SampleViewer/);await clear();
 await page.getByRole('button',{name:'Raid',exact:true}).click();await overlay.locator('#alert').waitFor({state:'visible'});assert.match(await overlay.locator('#alert-message').textContent(),/SampleStreamer/);await clear();
 await page.getByRole('button',{name:'30s ad',exact:true}).click();await overlay.locator('#ad').waitFor({state:'visible'});
 await overlay.reload();await overlay.locator('#ad').waitFor({state:'visible'});await clear();
 stage='tab editing';
 // Tabs keep unsaved values and history navigation restores the selected page.
 await show(page,'alerts');
 const follow=page.locator('#alert-cards .alert-card').filter({has:page.getByRole('heading',{name:'♡ New followers'})});
 await follow.getByLabel('Alert message').fill('Welcome {user}!');
 assert.equal(await page.locator('#save-status').textContent(),'Unsaved changes');
 await show(page,'commands');await page.getByRole('button',{name:'+ Add command',exact:true}).click();
 const counted=page.locator('.command-row').first();await counted.getByLabel('Track lifetime and stream counts').check();
 await counted.getByLabel('Reply',{exact:true}).fill('{stream} this stream, {lifetime} lifetime');
 await show(page,'alerts');assert.equal(await follow.getByLabel('Alert message').inputValue(),'Welcome {user}!');
 await page.goBack();await page.locator('#commands').waitFor({state:'visible'});
 await save();await page.reload();await page.locator('.command-row').first().waitFor();
 assert.equal(await counted.getByLabel('Track lifetime and stream counts').isChecked(),true);
 assert.match(await counted.locator('.command-counts').textContent(),/Lifetime: 0.*This stream: 0/);
 assert.match(await page.locator('#builtin-commands').textContent(),/!deathstats.*!watchtime.*!commands/);
 stage='keyboard and validation';
 // Keyboard tab navigation and deep links.
 await page.getByRole('tab',{name:'Commands',exact:true}).focus();await page.keyboard.press('ArrowRight');
 await page.locator('#first-chats').waitFor({state:'visible'});
 assert.equal(await page.getByRole('tab',{name:'First-chat greetings',exact:true}).getAttribute('aria-selected'),'true');
 await page.getByRole('button',{name:'+ Add user',exact:true}).click();
 await show(page,'alerts');
 await page.getByRole('button',{name:'Save all changes',exact:true}).click();
 await page.locator('#first-chats').waitFor({state:'visible'});
 assert.equal(await page.locator('#first-chats').getByLabel('Twitch username',{exact:true}).evaluate(el=>el===document.activeElement),true,'invalid hidden field must be revealed');
 const greeting=page.locator('.first-chat-card').first();await greeting.getByLabel('Twitch username').fill('SampleViewer');
 await greeting.getByLabel('Send chat message',{exact:true}).check();await greeting.getByLabel('Chat message',{exact:true}).fill('Welcome {user}!');
 await greeting.getByLabel('Enable First-chat alert',{exact:true}).check();await greeting.getByLabel('Alert message').fill('First chat: {user}');await save();
 await greeting.getByRole('button',{name:'Preview saved alert',exact:true}).click();await overlay.locator('#alert').waitFor({state:'visible'});assert.equal(await overlay.locator('#alert-message').textContent(),'First chat: sampleviewer');await clear();
 stage='subscriptions and rewards';
 // Subscription and reward controls remain functional after grouping.
 await show(page,'subscription-settings');const group=page.locator('.subscription-tier-group').first();await group.locator('summary').first().click();
 const tier=page.locator('[data-rule-key="subscription:prime"]');await tier.getByLabel('Customize Prime',{exact:true}).check();await tier.getByLabel('Alert message').fill('Prime: {user}');await save();
 await tier.getByRole('button',{name:'Preview saved alert',exact:true}).click();await overlay.locator('#alert').waitFor({state:'visible'});assert.equal(await overlay.locator('#alert-message').textContent(),'Prime: SampleViewer');await clear();
 await show(page,'reward-alerts');const checkin=page.locator('#reward-list .reward-card').first();await checkin.getByLabel('Count check-ins per viewer').check();await checkin.getByLabel('Check-in chat reply').fill('{user}: check-in #{checkins}');await save();
 await checkin.getByText('Viewer check-ins',{exact:true}).click();assert.match(await checkin.locator('.checkin-counts').textContent(),/SampleViewer: 7/);
 const before=(await(await page.request.get(base+'/api/state')).json()).checkins;await checkin.getByRole('button',{name:'Preview saved alert',exact:true}).click();assert.deepEqual((await(await page.request.get(base+'/api/state')).json()).checkins,before);await clear();
 await show(page,'reward-management');assert.match(await page.locator('.action-scope').textContent(),/apply directly to Twitch/);
 assert.equal(await page.locator('#create-reward-editor form').evaluate(el=>!!el.closest('#settings-form')),false,'reward forms must remain independent');
 await show(page,'connection');assert.equal(await page.getByRole('link',{name:'Connect '+identity.botName,exact:true}).getAttribute('href'),'/auth/twitch?role=bot');assert.equal(await page.getByRole('link',{name:'Connect '+identity.channelLogin,exact:true}).getAttribute('href'),'/auth/twitch');
 await page.waitForFunction(()=>document.querySelector('#socket-status').textContent.includes('Overlay connected'));
 stage='save errors and concurrent edits';
 // Save errors keep edits; edits made during an in-flight save remain dirty.
 await show(page,'alerts');await follow.getByLabel('Alert message').fill('Retry {user}');
 await page.route('**/api/settings',route=>route.fulfill({status:500,body:'Test save failure'}));
 await page.getByRole('button',{name:'Save all changes',exact:true}).click();await page.waitForFunction(()=>!dashboardSaving&&document.querySelector('#notice').textContent.includes('Test save failure'));
 assert.equal(await page.locator('#save-status').textContent(),'Unsaved changes');await page.unroute('**/api/settings');
 let release;const gate=new Promise(resolve=>release=resolve);
 await page.route('**/api/settings',async route=>{await gate;await route.continue()});
 await page.getByRole('button',{name:'Save all changes',exact:true}).click();await page.waitForFunction(()=>dashboardSaving);
 await follow.getByLabel('Alert message').fill('Latest {user}');release();await page.waitForFunction(()=>!dashboardSaving);
 assert.equal(await page.locator('#save-status').textContent(),'Unsaved changes');await page.unroute('**/api/settings');await save();
 await page.reload();await page.locator('#alert-cards .alert-card').first().waitFor();assert.equal(await follow.getByLabel('Alert message').inputValue(),'Latest {user}');
 stage='responsive navigation';
 // All pages fit narrow and wide screens; capture the actual editing layouts.
 for(const size of [{width:1512,height:1200},{width:390,height:844}]){
  await page.setViewportSize(size);
  for(const route of Object.keys(routes)){
   await show(page,route);assert.equal(await page.locator('.dashboard-panel:visible').count(),1);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'overflow on '+route+' at '+size.width);
  }
  await show(page,'first-chats');await page.screenshot({path:'/tmp/streamdesk-'+(size.width===390?'mobile':'desktop')+'.png',fullPage:true});
 }
 const live=await context.newPage();await live.goto(base+'/live');await live.waitForFunction(()=>document.querySelector('#feed-status').textContent==='Connected');
 if(process.env.STREAMDESK_TEST_PASSWORD_FILE){
  const link=await page.evaluate(async()=>(await(await fetch('/api/overlay-url')).json()).url);const obsContext=await browser.newContext({ignoreHTTPSErrors:true});const obs=await obsContext.newPage();assert.equal((await obs.goto(new URL(link,base).href)).status(),200);await obs.waitForFunction(()=>socket?.readyState===WebSocket.OPEN);assert.equal(new URL(obs.url()).search,'');assert.equal((await obsContext.request.get(base+'/api/state')).status(),401);await obs.reload();await obs.waitForFunction(()=>socket?.readyState===WebSocket.OPEN);await obsContext.close();
 }
 assert.deepEqual(errors,[]);console.log('Dashboard browser passed: tabs, keyboard/history navigation, cross-tab edits, validation, save failure and concurrent edits, persisted controls, previews, private OBS sessions, live WebSockets and responsive pages.');
 }catch(e){console.error('Failed at '+stage+': '+e.message);throw e}finally{await browser.close();clearTimeout(watchdog)}
})().catch(e=>{console.error(e);process.exit(1)});
