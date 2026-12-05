const {chromium}=require('playwright');const fs=require('fs');const assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',headless:true,args:['--no-sandbox','--disable-dev-shm-usage']});try{
 const context=await browser.newContext({ignoreHTTPSErrors:true,httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))},viewport:{width:1440,height:1000}});
 await context.route(/^https:\/\/cdn\.(betterttv\.net|7tv\.app)\//, route => route.request().url().includes('/broken/') ? route.abort() : route.fulfill({contentType:'image/gif',body:Buffer.from('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7','base64')}));
 await context.route('https://static-cdn.jtvnw.net/**',route=>route.request().url().includes('/broken/')?route.abort():route.fulfill({contentType:'image/gif',body:Buffer.from('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7','base64')}));
 const page=await context.newPage();const errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.goto(process.env.STREAMDESK_TEST_URL+'/live');await page.waitForFunction(()=>document.querySelector('#feed-status').textContent==='Connected');
 assert.match(await page.locator('#current-scene').textContent(),/Gameplay/);
 await page.waitForFunction(()=>document.querySelector('#live-chat').textContent.includes('Broken'));
 await page.waitForFunction(()=>document.querySelector('#live-chat').textContent.includes('Missing'));
 assert.equal(await page.locator('#live-chat img').count(),5);
 assert.equal(await page.locator('#live-chat img[src*="/25/static/"]').count(),1);
 assert.equal(await page.locator('#live-chat img[src*="/emotesv2_test/animated/"]').count(),1);
 assert.equal(await page.locator('#live-chat .emote-stack .emote-modifier').count(),1);
 assert.equal(await page.locator('#live-chat img[alt="Clap"]').count(),2);
 assert.equal(await page.locator('#live-chat img[alt="Seven"]').count(),1);
 assert.match(await page.locator('#live-chat').textContent(),/clap prefixClap/);
 assert.equal(await page.locator('#live-chat img[onerror]').count(),0);assert.match(await page.locator('#live-chat').textContent(),/<img/);
 assert.match(await page.locator('#live-redemptions').textContent(),/Checkin/);
 await page.getByRole('button',{name:'BRB',exact:true}).click();await page.waitForFunction(()=>document.querySelector('#current-scene').textContent==='On air: BRB');
 assert.equal(await page.getByRole('button',{name:'BRB',exact:true}).getAttribute('aria-pressed'),'true');
 assert.match(await page.locator('#ad-clock').textContent(),/^[45]:\d\d$/);
 await page.getByRole('button',{name:'Run 60-second ad now',exact:true}).click();await page.waitForFunction(()=>document.querySelector('#ad-state').textContent==='Ad running');
 assert.match(await page.locator('#ad-clock-label').textContent(),/remaining/);assert.equal(await page.locator('#run-ad').isDisabled(),true);

 for (const size of [{width:1920,height:1080},{width:1440,height:900},{width:1366,height:768}]) {
  await page.setViewportSize(size);
  assert(await page.evaluate(() => {
   const visible = ['.scenes-panel','.ads-panel','.chat-panel','.redemption-panel','.prediction-panel','#run-ad', '#scene-buttons'].every(selector => {
    const box = document.querySelector(selector).getBoundingClientRect();
    return box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth;
   });
   return visible && document.documentElement.scrollHeight <= innerHeight && document.documentElement.scrollWidth <= innerWidth;
  }), 'all live controls must fit widescreen viewport ' + size.width);
 }
 await page.setViewportSize({width:1920,height:1080});
 await page.screenshot({path:'/tmp/streamdesk-live-desktop.png',fullPage:true});await page.setViewportSize({width:390,height:844});await page.screenshot({path:'/tmp/streamdesk-live-mobile.png',fullPage:true});
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'live mobile overflow');assert.deepEqual(errors,[]);
 console.log('Live browser passed: scene switching, ad request/countdown, safe chat, redemptions, responsive layout. Mock OBS and Twitch only.');
}finally{await browser.close()}})().catch(e=>{console.error(e);process.exit(1)});
