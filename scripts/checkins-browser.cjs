const {chromium}=require('playwright');
const assert=require('node:assert/strict'),fs=require('node:fs');
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',args:['--no-sandbox']});
 try{
 const base=process.env.STREAMDESK_TEST_URL;
 const context=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1280,height:720},httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))}});
 const link=(await (await context.request.get(base+'/api/overlay-url')).json()).url;
 const obsContext=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1280,height:720}});
 const overlay=await obsContext.newPage(),errors=[];overlay.on('pageerror',e=>errors.push(e.message));
 await overlay.goto(new URL(link,base).href);await overlay.waitForFunction(()=>socket?.readyState===WebSocket.OPEN);
 const clear=async()=>{await context.request.post(base+'/api/clear',{headers:{'X-Streamdesk':'1'}});await overlay.locator('#checkin-card').waitFor({state:'hidden'})};
 // Check-in GIFs load for every slot, restart for repeated slots, and clear with media.
 for(let punch=1;punch<=10;punch++){
  await overlay.evaluate(punch=>{queue.push({id:`checkin-browser-${punch}`,kind:'redeem',user:'SampleViewer',message:'Check in',detail:'',color:'#ed408f',duration:10,at:new Date().toISOString(),checkinPunch:punch});next()},punch);
  await overlay.locator('#checkin-card').waitFor({state:'visible'});
  await overlay.waitForFunction(()=>{const i=document.getElementById('checkin-card');return i.complete&&i.naturalWidth===600});
  assert.match(await overlay.locator('#checkin-card').getAttribute('src'),new RegExp(`/punch-${punch}\\.gif\\?`));
  if(punch===10){await overlay.waitForTimeout(1900);await overlay.screenshot({path:'/tmp/streamdesk-checkin-card.png'})}
  await clear();assert.equal(await overlay.locator('#checkin-card').isVisible(),false);
 }
 await overlay.evaluate(()=>{queue.push({id:'repeat-card',kind:'redeem',user:'SampleViewer',message:'',detail:'',duration:2,at:new Date().toISOString(),checkinPunch:10,hideNotification:true});next()});
 await overlay.locator('#checkin-card').waitFor({state:'visible'});
 assert.match(await overlay.locator('#checkin-card').getAttribute('src'),/alert=repeat-card/);
 assert.equal(await overlay.locator('#alert').isVisible(),false);
 await overlay.locator('#checkin-card').waitFor({state:'hidden'});

 await overlay.evaluate(()=>{queue.push({id:'disable-card',kind:'redeem',duration:10,at:new Date().toISOString(),checkinPunch:3});next();apply({...settings,enabled:false})});
 assert.equal(await overlay.locator('#checkin-card').isVisible(),false);
 assert.deepEqual(errors,[]);
 console.log('Check-in browser passed: ten GIFs, repeated slot, hidden notification, expiry, clear and disable.');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
