// Observe automation and subscription health only; never emits stream events.
const {chromium}=require('playwright'),fs=require('fs'),assert=require('node:assert/strict');
let stage='startup';
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',args:['--no-sandbox','--host-resolver-rules=MAP phatstream.phat.wtf 10.80.0.85']});
 try {
  const context=await browser.newContext({httpCredentials:JSON.parse(fs.readFileSync('data/dashboard-login.json','utf8'))});
  const page=await context.newPage();
  stage='live page';assert.equal((await page.goto('https://phatstream.phat.wtf/live')).status(),200);
  stage='automatic chat mode';
  await page.waitForFunction(()=>control.chatMode?.known&&control.chatMode.applied&&!control.chatMode.error,null,{timeout:100000});
  stage='stream event subscriptions';
  await page.waitForFunction(async()=>{
   const s=await(await fetch('/api/status')).json();
   return s.status.subscriptions['stream.online']==='enabled'&&s.status.subscriptions['stream.offline']==='enabled';
  },null,{timeout:70000});
  console.log(await page.locator('#chat-mode-status').textContent());
  console.log('Automatic chat mode confirmed by Twitch; stream.online and stream.offline subscriptions enabled.');
 }finally{await browser.close()}
})().catch(()=>{console.error('Chat mode verification failed at '+stage+'; private values withheld.');process.exit(1)});
