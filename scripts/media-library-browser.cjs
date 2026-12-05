const {chromium}=require('playwright'),fs=require('node:fs'),assert=require('node:assert/strict');
const {show}=require('./dashboard-navigation.cjs');
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',headless:true,args:['--no-sandbox','--disable-dev-shm-usage']});
 try{
  const context=await browser.newContext({ignoreHTTPSErrors:true,httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))}});
  const page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));page.on('dialog',d=>d.accept());
  await page.goto(process.env.STREAMDESK_TEST_URL+'/#media-settings');
  await page.getByLabel('Upload media',{exact:true}).setInputFiles({name:'shared.mp3',mimeType:'audio/mpeg',buffer:Buffer.from('ID3'+ 'x'.repeat(1024))});
  await page.waitForFunction(()=>!mediaUploading&&mediaLibrary.files.length===1);
  // Use the same file in all six alert categories, including weighted choices.
  await page.evaluate(async()=>{
   const id=mediaLibrary.files[0].id;
   const alert=()=>({...JSON.parse(JSON.stringify(settings.rules.follow)),media:{audio:'',video:'',audios:[{file:id,weight:3}],combined:true,volume:100,muteVideo:false}});
   settings.rules.follow=alert();settings.subscriptionRules={'subscription:prime':alert()};
   settings.bitRules=[{...alert(),amount:100,match:'exact'}];settings.rewards[0]={...settings.rewards[0],...alert()};
   settings.commands.push({name:'!mediatest',reply:'hello',enabled:true,cooldown:15,access:'everyone',alert:alert()});
   settings.firstChats=[{login:'testviewer',enabled:true,messageEnabled:false,message:'Welcome {user}',alert:alert()}];
   await api('/api/settings','PUT',settings);
  });
  await page.reload();await page.waitForSelector('.media-library-row');
  const row=page.locator('.media-library-row');
  for(const name of ['New followers','Subscriptions · Prime','Bits · exactly 100','Reward · Checkin','Command · !mediatest','Greeting · testviewer'])assert.equal(await row.getByRole('link',{name,exact:true}).count(),1,name);
  assert.equal(await row.getByRole('button',{name:'Delete file',exact:true}).isDisabled(),true);
  await page.screenshot({path:'/tmp/streamdesk-media-library-desktop.png',fullPage:true});
  await page.setViewportSize({width:390,height:844});await page.screenshot({path:'/tmp/streamdesk-media-library-mobile.png',fullPage:true});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'Media attachments overflow mobile');
  await page.setViewportSize({width:1280,height:900});
  await row.getByRole('link',{name:'Greeting · testviewer',exact:true}).click();
  await page.locator('#first-chats').waitFor({state:'visible'});assert.equal(await page.locator('#first-chats .alert-media-settings').getAttribute('open'),'');
  // A draft removal still protects the saved file.
  await page.evaluate(()=>{for(const ref of mediaAttachments(settings))delete ref.rule.media;dirty=true});
  await show(page,'media-settings');assert.match(await row.textContent(),/Removal not saved/);
  assert.equal(await row.getByRole('button',{name:'Delete file',exact:true}).isDisabled(),true);
  await page.getByRole('button',{name:'Save all changes',exact:true}).click();await page.waitForFunction(()=>!dirty&&!dashboardSaving);
  assert.match(await row.textContent(),/Not attached/);
  // A newly selected, unsaved file is protected too.
  await page.evaluate(()=>{settings.rules.follow.media={video:'',audio:mediaLibrary.files[0].id,volume:100,muteVideo:false};dirty=true;renderMediaLibrary()});
  assert.match(await row.textContent(),/Unsaved attachment/);assert.equal(await row.getByRole('button',{name:'Delete file',exact:true}).isDisabled(),true);
  await page.evaluate(()=>{delete settings.rules.follow.media;dirty=false;renderMediaLibrary()});
  await page.getByLabel('Filter media',{exact:true}).selectOption('unused');
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'Media overflows mobile viewport');
  await row.getByRole('button',{name:'Delete file',exact:true}).click();await page.waitForFunction(()=>mediaLibrary.files.length===0);
  await page.reload();await page.getByText('No media yet.',{exact:false}).waitFor();
  assert.deepEqual(errors,[]);
  console.log('Media library browser passed: centralized upload, six attachment categories, navigation, saved/draft deletion protection, deletion persistence, and mobile layout.');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
