const {chromium}=require('playwright'),fs=require('fs'),assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/google-chrome-stable',args:['--no-sandbox']});
 try{
  const context=await browser.newContext({ignoreHTTPSErrors:true,httpCredentials:{username:'bryan',password:JSON.parse(fs.readFileSync(process.env.STREAMDESK_TEST_PASSWORD_FILE,'utf8'))},viewport:{width:1440,height:1000}});
  const page=await context.newPage();const errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto(process.env.STREAMDESK_TEST_URL+'/#reward-management');
  await page.getByRole('button',{name:'Refresh rewards',exact:true}).click();
  await page.getByRole('button',{name:'Create managed copy',exact:true}).click();
  const copied=page.locator('[data-reward-id="new-1"]');
  await copied.getByRole('button',{name:'Pause redemptions',exact:true}).click();
  await copied.getByRole('button',{name:'Resume redemptions',exact:true}).waitFor();
  await copied.getByRole('button',{name:'Enable reward',exact:true}).click();
  await page.waitForFunction(()=>document.querySelector('#reward-management-notice').textContent.includes('Disable the original'));
  await page.getByText('New game group',{exact:true}).click();
  const form=page.locator('#new-reward-group form');
  await form.getByRole('searchbox').fill('Phasmophobia');
  await form.getByRole('button',{name:'Search categories'}).click();
  await form.getByRole('combobox').selectOption('phas');
  await form.getByLabel('0 evi 0 sanity Event Map (Streamdesk)',{exact:true}).check();
  await form.getByRole('button',{name:'Create game group'}).click();
  await page.locator('#reward-group-list summary').filter({hasText:'Phasmophobia'}).waitFor();
  await page.waitForFunction(()=>!document.querySelector('[data-reward-id="new-1"]').textContent.includes('Enable reward'));
  await page.setViewportSize({width:390,height:844});
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'reward UI mobile overflow');
  assert.deepEqual(errors,[]);
  console.log('Reward browser passed: disabled copy, pause, ownership guard, category search, game grouping, mobile layout. Mock Twitch only.');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
