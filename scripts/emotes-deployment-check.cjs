// Read-only deployment check. Renders a local DOM sample; sends no Twitch chat.
const {chromium}=require('playwright'),fs=require('fs'),assert=require('node:assert/strict');
let stage="startup";
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',headless:true,args:['--no-sandbox','--host-resolver-rules=MAP phatstream.phat.wtf 10.80.0.85']});
 try {
  const context=await browser.newContext({httpCredentials:JSON.parse(fs.readFileSync('data/dashboard-login.json','utf8')),viewport:{width:1920,height:1080}});
  const page=await context.newPage();
  assert.equal((await page.goto('https://phatstream.phat.wtf/live')).status(),200);
  stage="provider catalogue";
  await page.waitForFunction(()=>['Twitch','BTTV','7TV'].every(provider=>Object.values(control.emotes||{}).some(e=>e.provider===provider)));
  const counts=await page.evaluate(()=>{
   const entries=Object.values(control.emotes);
   const sample=chatMessage(['BTTV','7TV'].map(provider=>entries.find(e=>e.provider===provider&&!e.zeroWidth).code).join(' '));
   sample.append(chatMessage('Kappa',[{text:'Kappa',url:'https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0'}]));sample.id='emote-verification';document.body.append(sample);
   return Object.fromEntries(['Twitch','BTTV','7TV'].map(provider=>[provider,entries.filter(e=>e.provider===provider).length]));
  });
  stage="CDN images";
  await page.waitForFunction(()=>{const imgs=document.querySelectorAll('#emote-verification img');return imgs.length===3&&[...imgs].every(i=>i.complete&&i.naturalWidth>0)});
  await page.locator('#emote-verification').evaluate(el=>el.remove());
  console.log('Live emote verification passed: Twitch, BTTV, and 7TV images loaded. Resolved catalogue counts: '+JSON.stringify(counts)+'. No Twitch messages sent.');
 }finally{await browser.close();}
})().catch(()=>{console.error('Live emote verification failed at '+stage+'; private values withheld.');process.exit(1)});
