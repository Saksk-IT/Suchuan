const {webkit}=require('playwright-core');
const preview = require('node:path').resolve(__dirname,'../../build/web-preview');
const {pathToFileURL}=require('node:url');
const path=require('node:path');
const assert=require('node:assert/strict');
(async()=>{
const browser=await webkit.launch({headless:true});
try{
 const pg=await browser.newPage({viewport:{width:970,height:666}});
 pg.setDefaultTimeout(7500);
 const errors=[];
 pg.on('pageerror',e=>errors.push(e.message));
 pg.on('console',m=>{if(m.type()==='error')errors.push(m.text())});
 await pg.addInitScript(()=>{window.sent=[];window.webkit={messageHandlers:{suchuan:{postMessage(v){window.sent.push(v==='ready'?v:JSON.parse(v))}}}}});
 await pg.goto(pathToFileURL(path.join(preview,'index.html')).href);
 const send=()=>pg.evaluate(()=>window.sent.at(-1));
 assert.equal(await send(),'ready');
 const peer={ID:'peer123',Name:'工作电脑',IP:'192.168.1.6',Online:true,Send:true,Receive:true};
 const s={Name:'书房的 Mac',IP:'192.168.1.25',Version:'0.1.4',Serial:0,First:true,Prepare:false,Connecting:false,Peers:[],Nearby:[peer],Pair:null,Settings:{Text:true,Files:true,Images:true,PNG:true,Reconnect:true,Theme:0,Days:1,CacheMB:1024},Rows:[],Logs:[]};
 async function update(){await pg.evaluate(data=>window.render(data),s)}
 const shot=async name=>pg.screenshot({path:path.join(preview,'wk-'+name+'.png')});
 const click=async sel=>pg.locator(sel).first().click();
 const nav=async to=>click('aside [data-op='+to+']');
 const check=async op=>assert.equal((await send()).Op,op);
 await update();await shot('welcome');
 await pg.fill('#input','我的电脑');await click('[data-op=saveAdd]');await check('name');
 s.First=false;await update();await check('scan');await shot('add');
 await pg.fill('#input','192.168.1.6');s.Logs=[{Message:'正在连接',At:new Date().toISOString()}];await update();assert.equal(await pg.inputValue('#input'),'192.168.1.6');
 await pg.press('#input','Enter');assert.deepEqual(await send(),{Op:'manual',ID:'',Value:'192.168.1.6'});
 s.Connecting=true;s.Pair={Code:'004370',Peer:{ID:peer.ID,Name:peer.Name,Addr:peer.IP+':47861'}};
 await update();await shot('pair');await click('[data-op=agree]');assert.deepEqual(await send(),{Op:'agree',ID:peer.ID,Value:'004370'});
 s.Pair=null;s.Connecting=false;s.Nearby=[];s.Peers=[peer,{...peer,ID:'d2',Name:'客厅电脑',IP:'192.168.1.7'},{...peer,ID:'d3',Name:'备用笔记本',IP:'192.168.1.8',Online:false}];
 s.Rows=['图片','文字','文件夹'].map((Label,i)=>({Key:'r'+i,Label,Size:[1363122,122,64620811][i],Name:s.Peers[i].Name,Out:i===1,Status:i===2?'已传完':'已同步',At:new Date(Date.now()-i*60000).toISOString()}));
 await update();await nav('home');await shot('overview');await click('[data-op=pause]');await check('pause');
 await click('.switches .toggle');await check('switch');
 await click('.device');await click('[data-op=receive]');await check('receive');await click('[data-op=askRemove]');await click('[data-op=remove]');await check('remove');
 await nav('settings');await pg.selectOption('[data-select=theme]','2');await check('theme');s.Settings.Theme=2;await update();await shot('settings');
 await pg.setViewportSize({width:810,height:555});
 s.Prepare=true;s.Rows[0].Status='传输中';s.Rows[0].Done=325548;await update();
 for(const k of ['settings','logs','devices','history','home']){
    await nav(k);
    const overflow=await pg.evaluate(()=>{const el=document.querySelector('main');return el.scrollWidth-el.clientWidth});
    assert.equal(overflow,0,k+' overflow');
    if(k==='history'){await click('[data-op=prepare]');await check('prepare');await click('[data-op=cancel]');await check('cancel')}
 }
 await shot('min');
 s.Peers[0].Name='<img src=a onerror=alert("hi")>';await update();assert.equal(await pg.locator('.device img').count(),0);
 assert.deepEqual(errors,[]);
 console.log('Passed first run, discovery, manual IP, six digits, peer permissions, removal, pause, categories, settings, file actions, five pages, dark mode and escaping');
}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})
