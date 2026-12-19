const {webkit}=require('playwright-core');
const preview = require('node:path').resolve(__dirname,'../../build/web-preview');
const {pathToFileURL}=require('node:url');
const path=require('node:path');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await webkit.launch({headless:true});
 try {
  const page=await browser.newPage({viewport:{width:970,height:666}});
  page.setDefaultTimeout(7500);
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.addInitScript(()=>{window.sent=[];window.webkit={messageHandlers:{suchuan:{postMessage(v){window.sent.push(v==='ready'?v:JSON.parse(v))}}}}});
  await page.goto(pathToFileURL(path.join(preview,'index.html')).href);
  const s={Name:'书房的 MacBook Air',IP:'192.168.1.153',Version:'0.1.4',Serial:0,First:false,Prepare:false,Connecting:false,Peers:[{ID:'abc',Name:'工作电脑',System:'Windows',IP:'192.168.1.147',Online:true,Send:true,Receive:true}],Nearby:[],Pair:null,Settings:{Text:true,Files:true,Images:true,PNG:true,Reconnect:true,Theme:0,Days:1,CacheMB:1024,AutoMode:1,Check:true},Rows:[],Logs:[],Update:{Stage:'current',Message:'GitHub 上没有更新的正式版'}};
  const update=()=>page.evaluate(data=>window.render(data),s);
  const click=op=>page.locator('[data-op='+op+']').first().click();
  const check=async op=>{await click(op);assert.equal(await page.evaluate(()=>window.sent.at(-1).Op),op)};
  const shot=async name=>page.screenshot({path:path.join(preview,'wk-'+name+'.png')});
  await update();await click('devices');
  assert.match(await page.locator('main').innerText(),/已连接 1 台设备，共配对 1 台/);
  assert.match(await page.locator('.this-mac').innerText(),/macOS · 192.168.1.153/);
  assert.match(await page.locator('.paired-list').innerText(),/Windows · 192.168.1.147/);
  await shot('devices');
  await page.locator('.this-mac').click();assert.equal(await page.inputValue('#input'),s.Name);await click('close');
  await click('add');assert.equal(await page.locator('dialog [data-op=manual]').count(),1);await click('close');
  s.Prepare=true;s.Rows=[{Key:'1',Label:'文件',Size:22050,Name:'工作电脑',Status:'待准备',At:'2026-01-01T12:00:00Z'}];
  await update();await click('history');await shot('history');await check('chooseFiles');await check('prepare');s.Prepare=false;s.Prepared=true;s.CacheUsed=5368709120;await update();await check('openFiles');await shot('prepared');
  await click('settings');assert.match(await page.locator('main').innerText(),/已用 5.0 GB/);await check('checkUpdate');assert.match(await page.locator('main').innerText(),/GitHub Releases/);assert.equal(await page.locator('[data-op=importUpdate],[data-id=Share]').count(),0);
  await page.selectOption('[data-select=autoMode]','2');
  assert.deepEqual(await page.evaluate(()=>window.sent.at(-1)),{Op:'autoMode',ID:'',Value:'2'});
  await page.locator('[data-id=Check]').click();assert.equal(await page.evaluate(()=>window.sent.at(-1).ID),'Check');
  await shot('github');s.Update={Stage:'available',Candidate:{Manifest:{Version:'0.1.5',Size:3600000,Notes:'<img src=x onerror=alert(0)>'}}};
  await update();assert.equal(await page.locator('.release img').count(),0);await check('downloadUpdate');
  s.Update.Stage='download';s.Update.Percent=46;await update();await check('cancelUpdate');
  s.Update.Stage='ready';s.Update.Candidate.Manifest.Notes='文件收发和设备显示改进';await update();await check('installUpdate');await check('deferUpdate');await shot('updates');
  await page.setViewportSize({width:810,height:555});s.Settings.Theme=2;
  for(const stage of ['available','ready','checking','download','current','error']){
   s.Update.Stage=stage;await update();
   assert.ok(await page.evaluate(()=>{const m=document.querySelector('main');return m.scrollWidth<=m.clientWidth}));
  }
  assert.deepEqual(errors,[]);
  console.log('WebKit 0.1.4: device counts and platform, picker, preparation, update controls and status transitions passed.');
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})
