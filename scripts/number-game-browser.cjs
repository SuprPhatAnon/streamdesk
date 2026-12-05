const {chromium}=require('playwright'),fs=require('fs'),assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',args:['--no-sandbox']});
 try{
 const base=process.env.STREAMDESK_TEST_URL,c=await browser.newContext({ignoreHTTPSErrors:true,httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))}}),page=await c.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.goto(base);const link=await page.evaluate(async()=>(await(await fetch('/api/overlay-url')).json()).url);
 const oc=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1280,height:720}}),obs=await oc.newPage();obs.on('pageerror',e=>errors.push(e.message));await obs.goto(new URL(link,base).href);await obs.waitForFunction(()=>socket?.readyState===WebSocket.OPEN);
 assert.equal((await oc.request.get(base+'/static/number-game.js')).status(),200);assert.equal((await oc.request.get(base+'/static/number-game.css')).status(),200);assert.equal((await oc.request.get(base+'/game-lab')).status(),401);
 const send=async(id,text)=>{const r=await c.request.post(base+'/test-number-game?'+new URLSearchParams({id,text}));assert.equal(r.status(),200);return r.json()};
 await send('viewer','!startgame number 100');assert.equal(await obs.locator('#number-game').isVisible(),false);
 const started=await send('mod','!startgame number 100');assert.equal('target' in started,false);await obs.locator('#number-game').waitFor({state:'visible'});assert.match(await obs.locator('.number-game-timer').textContent(),/^[23]:[05]\d$/);
 await send('first','40');await send('second','60');await obs.waitForFunction(()=>document.querySelectorAll('.number-game-dot').length===2);
 assert.ok(Math.abs(parseFloat(await obs.locator('[data-id=first]').evaluate(n=>n.style.left))-40/99*100)<.01);
 await send('first','41');await send('first','40');await obs.reload();await obs.waitForFunction(()=>document.querySelectorAll('.number-game-dot').length===2);assert.equal(await obs.locator('.number-game-target').count(),0);
 await c.request.post(base+'/test-number-game?action=finish');await obs.locator('.number-game-result').waitFor({state:'visible'});assert.match(await obs.locator('.number-game-result').textContent(),/Viewersecond wins with 60.*50/);assert.equal(await obs.locator('.number-game-target').count(),1);
 await send('mod','!resetgame number');await obs.locator('#number-game').waitFor({state:'hidden'});
 await send('mod','!startgame number 1000');await send('edge','999');await obs.waitForFunction(()=>document.querySelector('[data-id=edge]')?.style.left==='100%');
 for(const size of [{width:1920,height:1080},{width:1280,height:720},{width:640,height:480},{width:390,height:844}]){await obs.setViewportSize(size);const box=await obs.locator('#number-game').boundingBox();assert.ok(box.x>=0&&box.x+box.width<=size.width&&box.y+box.height<=size.height,'game outside canvas: '+JSON.stringify({size,box}))}
 await obs.setViewportSize({width:1280,height:720});
 await obs.evaluate(()=>numberGame.update({visible:true,limit:100,endsAt:new Date(Date.now()+100000).toISOString(),guesses:Array.from({length:150},(_,i)=>({id:'v'+i,name:'Viewer'+i,value:i%100,order:i}))}));assert.equal(await obs.locator('.number-game-dot').count(),150);assert.match(await obs.locator('.number-game-footer').textContent(),/Scroll names/);await obs.screenshot({path:'/tmp/streamdesk-number-game-crowd.png'});
 // Equal/nearby guesses remain static across timer ticks and append in chronological order.
 const checkStatic=async target=>{
  await target.evaluate(()=>numberGame.update({visible:true,limit:100,endsAt:'2099-01-01T00:00:00Z',guesses:Array.from({length:9},(_,i)=>({id:'stack'+i,name:'Stack'+i,value:50+i%2,order:i})).reverse()}));
  const positions=()=>target.locator('.number-game-guess').evaluateAll(ns=>ns.map(n=>({id:n.dataset.guessId,top:n.style.top,left:n.style.left})));
  const before=await positions();assert.equal(before.length,9);assert.deepEqual(before.map(n=>n.id),Array.from({length:9},(_,i)=>'stack'+i));assert.deepEqual(before.map(n=>parseInt(n.top)),Array.from({length:9},(_,i)=>i*29));
  await target.waitForTimeout(4500);assert.deepEqual(await positions(),before);
  await target.evaluate(()=>{document.querySelector('.number-game-labels').scrollTop=80;numberGame.update({visible:true,limit:100,endsAt:'2099-01-01T00:00:00Z',guesses:Array.from({length:10},(_,i)=>({id:'stack'+i,name:'Stack'+i,value:50+i%2,order:i}))})});assert.deepEqual((await positions()).slice(0,9),before);assert.equal(await target.locator('.number-game-labels').evaluate(n=>n.scrollTop),80);
 };
 await checkStatic(obs);
 const requests=[];await page.goto(base+'/game-lab');page.on('request',r=>requests.push(r.url()));await page.getByRole('button',{name:'Start three-minute game'}).click();await page.getByRole('button',{name:'Send guess'}).click();await page.locator('#value').fill('43');await page.getByRole('button',{name:'Send guess'}).click();assert.equal(await page.locator('.number-game-dot').count(),1);assert.equal(await page.locator('.number-game-dot').getAttribute('data-value'),'43');await page.getByRole('button',{name:'Advance to deadline'}).click();assert.match(await page.locator('.number-game-result').textContent(),/BerryNice wins with 43/);await page.screenshot({path:'/tmp/streamdesk-number-game-result.png'});await checkStatic(page);await page.getByRole('button',{name:'Reset and hide'}).click();assert.equal(await page.locator('#number-game').isVisible(),false);assert.equal(requests.some(u=>/\/api\/|\/ws|twitch/.test(u)),false);assert.deepEqual(errors,[]);
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
