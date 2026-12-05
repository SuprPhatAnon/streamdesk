const {chromium}=require('playwright'),fs=require('node:fs'),assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',headless:true,args:['--no-sandbox','--disable-dev-shm-usage']});
 try {
  const base=process.env.STREAMDESK_TEST_URL;
  const context=await browser.newContext({ignoreHTTPSErrors:true,httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))}});
  const page=await context.newPage(), errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto(base+'/#emote-settings');await page.waitForSelector('#emote-bounce-settings input');
  assert.equal(await page.getByLabel('Enable bouncing emotes').isChecked(),true);
  await page.getByLabel(/^Chat emote effect/).selectOption('spiral');
  await page.getByLabel(/^Raids emote effect/).selectOption('fountain');
  await page.getByLabel(/^Follows emote effect/).selectOption('off');
  await page.getByLabel('Emotes per event burst').fill('60');
  await page.getByLabel('Emote lifetime (seconds)').fill('3');
  await page.getByLabel('Maximum emotes on screen').fill('4');
  await page.getByLabel('Bounce speed (px/second)').fill('400');
  await page.getByRole('button',{name:'Save all changes',exact:true}).first().click();await page.waitForFunction(()=>!dirty);
  await page.reload();await page.waitForSelector('#emote-bounce-settings input');
  assert.equal(await page.getByLabel('Maximum emotes on screen').inputValue(),'4');
  assert.equal(await page.getByLabel(/^Chat emote effect/).inputValue(),'spiral');
  assert.equal(await page.getByLabel(/^Raids emote effect/).inputValue(),'fountain');
  assert.equal(await page.getByLabel(/^Follows emote effect/).inputValue(),'off');
  assert.equal(await page.getByLabel('Emotes per event burst').inputValue(),'60');
  const link=await page.evaluate(async()=>(await(await fetch('/api/overlay-url')).json()).url);
  const obs=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:320,height:180}});
  await obs.route(/^https:\/\/(static-cdn\.jtvnw\.net|cdn\.7tv\.app|cdn\.betterttv\.net)\//,r=>r.fulfill({contentType:'image/svg+xml',body:'<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><circle cx="32" cy="32" r="30" fill="#fcd34d"/></svg>'}));
  const overlay=await obs.newPage();overlay.on('pageerror',e=>errors.push(e.message));
  await overlay.addInitScript(()=>{Math.random=()=>0});
  await overlay.goto(link);await overlay.waitForFunction(()=>socket.readyState===WebSocket.OPEN && settings?.enabled);
  assert.equal((await obs.request.get(base+'/static/emote-bounce.js')).status(),200);
  assert.equal((await obs.request.get(base+'/api/state')).status(),401);
  await page.getByRole('button',{name:'Preview saved emote bounce'}).click();
  await overlay.waitForFunction(()=>document.querySelector('.bouncing-emote img')?.naturalWidth>0);
  const movement=await overlay.evaluate(async()=>{
   const samples=[];
   for(let i=0;i<80;i++) { const box=document.querySelector('.bouncing-emote').getBoundingClientRect();samples.push({x:box.x,y:box.y,right:box.right,bottom:box.bottom});await new Promise(r=>setTimeout(r,20)); }
   return samples;
  });
  assert(movement.every(p=>p.x>=0 && p.y>=0 && p.right<=320.1 && p.bottom<=180.1),'particle left canvas');
  assert(movement.some((p,i)=>i>0 && p.x<movement[i-1].x),'did not bounce off edge');
  await overlay.waitForFunction(()=>document.querySelectorAll('.bouncing-emote').length===0,{},{timeout:5000});
  await page.getByRole('button',{name:'Preview explosion',exact:true}).click();
  await overlay.waitForFunction(()=>document.querySelectorAll('[data-effect="explosion"]').length===4);
  await overlay.evaluate(()=>emoteBounce.clear());
  // Identical images remain separate particles within and across messages.
  await overlay.evaluate(()=>{
    const url='https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0';
    emoteBounce.burst({style:'bounce',at:new Date().toISOString(),items:[[url],[url]]});
    emoteBounce.burst({style:'bounce',at:new Date().toISOString(),items:[[url]]});
  });
  assert.equal(await overlay.locator('.bouncing-emote').count(),3);
  assert.equal(await overlay.locator('.bouncing-emote img').evaluateAll(images=>new Set(images.map(i=>i.src)).size),1);
  await overlay.evaluate(()=>emoteBounce.clear());
  // A mixed-provider burst obeys the cap and preserves zero-width layers.
  await overlay.evaluate(()=>emoteBounce.burst({style:'bounce',at:new Date().toISOString(),items:[
   ['https://cdn.7tv.app/emote/test/2x.webp','https://cdn.7tv.app/emote/hat/2x.webp'],
   ...Array.from({length:7},()=>['https://cdn.betterttv.net/emote/test/2x'])]}));
  assert.equal(await overlay.locator('.bouncing-emote').count(),4);
  assert.equal(await overlay.locator('.bouncing-emote').first().locator('img').count(),2);
  await page.evaluate(()=>api('/api/clear','POST'));await overlay.waitForFunction(()=>document.querySelectorAll('.bouncing-emote').length===0);
  await overlay.evaluate(()=>emoteBounce.burst({style:'bounce',at:new Date().toISOString(),items:[['https://evil.invalid/emote.png']]}));
  assert.equal(await overlay.locator('.bouncing-emote').count(),0);
  for (const style of ['explosion','rain','fountain','spiral']) {
    await overlay.evaluate(style=>{
      emoteBounce.configure({enabled:true,size:64,duration:3,max:80,speed:2400},true);
      emoteBounce.burst({style,at:new Date().toISOString(),items:Array.from({length:48},()=>['https://cdn.7tv.app/emote/test/2x.webp'])});
    },style);
    assert.equal(await overlay.locator('.bouncing-emote').count(),48);
    const first=await overlay.locator('.bouncing-emote').first().boundingBox();
    await overlay.waitForTimeout(100);
    assert.notDeepEqual(await overlay.locator('.bouncing-emote').first().boundingBox(),first);
    assert.equal(await overlay.locator('.bouncing-emote').first().getAttribute('data-effect'),style);
    await overlay.evaluate(()=>emoteBounce.clear());
  }
  await overlay.emulateMedia({reducedMotion:'reduce'});
  await page.getByRole('button',{name:'Preview saved emote bounce'}).click();await overlay.locator('.bouncing-emote').waitFor();
  const before=await overlay.locator('.bouncing-emote').boundingBox();await overlay.waitForTimeout(200);
  assert.deepEqual(await overlay.locator('.bouncing-emote').boundingBox(),before);
  await page.getByLabel('Enable bouncing emotes').uncheck();
  await page.getByRole('button',{name:'Save all changes',exact:true}).first().click();await page.waitForFunction(()=>!dirty);
  await overlay.waitForFunction(()=>document.querySelectorAll('.bouncing-emote').length===0);
  assert.equal((await page.request.post(base+'/api/test/emotes',{headers:{'X-Streamdesk':'1'}})).status(),409);
  assert.deepEqual(errors,[]);
  console.log('Emote bounce browser passed: settings persistence, OBS-only access, live preview, movement and edge bounce, expiry, mixed providers and modifiers, cap, all burst effects at 2400px/s, event settings, Clear, disabled mode, reduced motion, URL restriction.');
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
