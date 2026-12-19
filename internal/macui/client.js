'use strict';
const $ = id => document.getElementById(id);
const modal = $('modal');
const system = matchMedia('(prefers-color-scheme: dark)');
const esc = text => String(text ?? '').replace(/[&<>"']/g, c =>
    ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[c]));
const post = (Op, ID='', Value='') => window.webkit.messageHandlers.suchuan.postMessage(JSON.stringify({Op,ID,Value}));
let state, page='home', sheet='', selected='', lastNotice=0, toastTimer, sendingName=false;
const paths = {
  home:'M3 10 12 2l9 8v11h-7v-7h-4v7H3Z',
  devices:'M11 17H3V4h17v4M8 17v4M5 21h6M15 10h7v12h-7z',
  history:'M3 11a9 9 0 1 1 2 7M3 5v6h6m3-4v6l3 2',
  logs:'M6 3h12v18H6zM9 8h6M9 12h6M9 16h4',
  settings:'M12 3l3 2 3 .3 1 3 2 3.7-2 3.7-1 3-3 .3-3 2-3-2-3-.3-1-3L3 12l2-3.7 1-3L9 5z M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z',
  laptop:'M4 4h16v13H4zM2 20h20', plus:'M5 12h14M12 5v14', next:'m9 5 7 7-7 7',
  pause:'M8 5v14M16 5v14', play:'M6 4v16l13-8z', close:'m6 6 12 12M18 6 6 18',
  shield:'M12 2 4 5v7q0 6 8 10 8-4 8-10V5zM8 12l3 3 5-6',
  check:'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M7 12l3 3 7-7',
  text:'M4 8V5h16v3M12 5v15m-3 0h6',
  image:'M3 4h18v16H3zM4 17l5-5 3 3 4-5 4 5M8 8h.1',
  file:'M2 19V5h8l2 3h10v11zM2 11h20',
  send:'M5 19 19 5M8 5h11v11',receive:'M19 5 5 19M16 19H5V8',
  refresh:'M20 10a8 8 0 1 0-1 7M20 4v6h-6',
  warn:'M12 3 2 21h20ZM12 10v4m0 3v.1',
  link:'M9 14l6-6M6 10l-2 2a5 5 0 1 0 7 7l2-2m5-3 2-2a5 5 0 1 0-7-7l-2 2',
};
function icon(name) {
  if (name==='screen') return '<svg viewBox="0 0 50 42" aria-hidden="true"><path fill="#95a6c4" d="M21 29h8l2 7h5v2H14v-2h5z"/><rect x="2" y="4" width="46" height="28" rx="3.2" fill="#233e66"/><rect x="4" y="6" width="42" height="24" rx="1.5" fill="#82caff"/><path d="M4 26C21 25 22 6 35 12Q41 16 46 11V30H4Z" fill="#367fff"/><path d="M8 30C22 28 24 10 35 12Q28 23 46 19V30Z" fill="#174ee1"/><path d="M14 30C22 29 28 11 35 12" stroke="#d2f7ff" fill="none"/></svg>';
  return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${paths[name]}"/></svg>`;
}
const pages = {home:'同步概览',devices:'我的设备',history:'传输记录',logs:'诊断日志',settings:'应用设置'};
const categories = [['Text','文字与表格','text'],['Images','截图与图片','image'],['Files','文件与文件夹','file']];
function button(op,label,cls='btn',sym='',id='') {
  return `<button class="${cls}" data-op="${op}" data-id="${esc(id)}">${sym?icon(sym):''}${esc(label)}</button>`;
}
function toggle(op,id,title,on) {
  return `<button data-op="${op}" data-id="${esc(id)}" role="switch" class="toggle" aria-checked="${on}" aria-label="${esc(title)}"></button>`;
}
const heading = (title,right='') => `<div class="heading"><h1>${title}</h1>${right}</div>`;
const section = (title,right='') => `<div class="section"><h2>${title}</h2>${right}</div>`;
const tag = `<span class="tag">${icon('shield')}局域网加密直连</span>`;
const kind = k => `<span class="kind ${k}">${icon(k)}</span>`;
const empty = (sym,msg) => `<div class="empty">${icon(sym)}${msg}</div>`;
function bytes(n) {
  let unit=0;
  while (n>=1024 && unit<4) {n/=1024;unit++}
  return (unit?n.toFixed(1):n)+' '+['B','KB','MB','GB','TB'][unit];
}
function clock(at) {
  const d=new Date(at);
  return [d.getHours(),d.getMinutes(),d.getSeconds()].map(v=>String(v).padStart(2,'0')).join(':');
}
function records(rows) {
  if (!rows.length) return empty('history','复制内容后，这里会显示传输进度和结果');
  return rows.map(r=>{
    const type=r.Label==='图片'?'image':['文字','表格','富文本'].includes(r.Label)?'text':'file';
    const active=r.Status==='传输中', ok=['已同步','已传完','可粘贴'].includes(r.Status);
    const note=active&&r.Size ? Math.floor(100*r.Done/r.Size)+'%' : esc(r.Status);
    const failed=['已中断','读取失败','未接收','准备失败','空间不足','需升级','清单过大'].includes(r.Status);
    const sym=active?'refresh':ok?'check':failed?'warn':'history';
    return `<div class="record"><span class="row">${kind(type)}${esc(r.Label)} <small>${bytes(r.Size)}</small></span>
      <span class="row">${icon(r.Out?'send':'receive')}<span class="cut">${r.Status==='读取失败'?'本机文件':(r.Out?'发往 ':'来自 ')+esc(r.Name)}</span></span>
      <span class="status ${ok?'good':failed?'danger':''}">${icon(sym)}${note}${active?button('cancel','取消','link','',r.Key):''}</span>
      <time>${clock(r.At)}</time></div>`;
  }).join('');
}
const address = d => [d.System,d.IP].filter(Boolean).map(esc).join(' · ');
function deviceList(nearby) {
  const peers=nearby?state.Nearby:state.Peers;
  if (!peers.length) return nearby?empty('devices','暂无未配对的设备，可在下方输入对方 IP。'):empty('devices','点击右上角的「添加设备」开始配对');
  return peers.map(d=>{
    const perms=d.Send&&d.Receive?'双向收发':d.Send?'仅发送':d.Receive?'仅接收':'已停用';
    return `<button class="entry ${!nearby&&!d.Online?'offline':''}" data-op="${nearby?'pair':'peer'}" data-id="${esc(d.ID)}">
      ${icon('screen')}<div><b class="cut">${esc(d.Name)}</b><p>${address(d)}${nearby?'':' · '+perms}</p></div>
      ${nearby?'<span class="link">配对</span>':online(d)}${icon('next')}</button>`;
  }).join('');
}
function devicesPage(){
  const count=state.Peers.filter(d=>d.Online).length;
  return heading('我的设备',button('add','添加设备','btn primary','plus'))+
    `<p class="peer-count">已连接 ${count} 台设备，共配对 ${state.Peers.length} 台</p>`+
    section('本机')+
    `<button class="entry this-mac" data-op="me">${icon('laptop')}<div><b class="cut">${esc(state.Name)}</b><p>macOS · ${esc(state.IP)}</p></div><span class="link">编辑</span></button>`+
    section('已配对的设备')+
    `<div class="paired-list">${deviceList(false)}</div>
    <p class="hint row">${icon('shield')}这里只显示与这台 Mac 直接配对的设备。要和第三台电脑互传，请单独配对。</p>`;
}
const online = d => `<small class="${d.Online?'good':''}"><i class="dot ${d.Online?'online':''}"></i>${d.Online?'在线':'离线'}</small>`;
function deviceCards() {
  if (!state.Peers.length) return `<div class="intro empty">${icon('devices')}<div><b>在两台电脑上打开速传</b><p>添加设备后，在一端复制，到另一端直接粘贴。</p></div>${button('add','添加设备','btn primary','plus')}</div>`;
  let cards=state.Peers.slice(0,3).map(d=>`<button class="device ${d.Online?'':'offline'}" data-op="peer" data-id="${esc(d.ID)}">${icon('screen')}<span><b class="cut">${esc(d.Name)}</b>${online(d)}</span>${icon('next')}</button>`).join('');
  if (state.Peers.length<3) cards+=button('add','添加设备','device new','plus');
  return '<div class="devices">'+cards+'</div>';
}
function overview() {
  const count=state.Peers.filter(d=>d.Online).length, paused=state.Settings.Paused;
  const title=paused?'同步已暂停':count?'同步运行中':state.Peers.length?'等待设备上线':'等待配对';
  const detail=paused?'已停止收发新的剪贴板内容':count?'已连接 '+count+' 台设备  ·  局域网直连':state.Peers.length?'请确认两台电脑连接到同一局域网':'连接同一局域网的 Mac 或 Windows 电脑';
  const action=!paused&&!state.Peers.length?button('add','添加设备','btn primary','plus'):button('pause',paused?'恢复同步':'暂停同步','btn',paused?'play':'pause');
  const controls=categories.map(([key,label,sym])=>`<div class="line"><span class="row">${kind(sym)}${label}</span>${toggle('switch',key,label,state.Settings[key])}</div>`).join('');
  return `<div class="hero"><h1><i class="dot ${paused?'paused':count?'online':''}"></i>${title}</h1><p>${detail}</p>${action}</div>
    ${section('我的设备',state.Peers.length?button('devices','管理设备','link','devices'):tag)}
    ${deviceCards()}
    ${section('同步内容')}<div class="switches">${controls}</div>
    ${section('最近活动',button('history','查看全部 ›','link'))}
    ${prepare()}${records(state.Rows.slice(0,3))}`;
}
function prepare(){
  if(state.Prepared)return `<div class="line file-offer"><div><b>已准备好文件</b><p>可按 ⌘V 粘贴，或打开文件夹拖入上传区。</p></div>${button('openFiles','打开文件夹','btn primary','file')}</div>`;
  return state.Prepare?`<div class="line file-offer"><div><b>已收到文件清单</b><p>可到访达按 ⌘V。粘贴到聊天或网页前，可先准备文件。</p></div>${button('prepare','准备文件','btn primary','file')}</div>`:'';
}
function setting(label,desc,control) {
  return `<div class="line"><div>${label}${desc?'<p>'+desc+'</p>':''}</div>${control}</div>`;
}
function select(op,value,options,title) {
  return `<select aria-label="${title}" data-select="${op}">${options.map(([id,s])=>`<option value="${id}" ${value===id?'selected':''}>${s}</option>`).join('')}</select>`;
}
function updatePanel() {
  const p=state.Settings, u=state.Update||{}, candidate=u.Candidate?.Manifest||{};
  const v=esc(candidate.Version), version='速传 '+esc(state.Version);
  let title=version, detail=u.Message?esc(u.Message):'macOS 13 及以上 · Apple 芯片', control=button('checkUpdate','检查更新','btn','refresh');
  switch(u.Stage){
    case 'checking': title='正在查询已配对的设备';control=button('cancelUpdate','取消检查');break;
    case 'verify': title='正在验证更新包';control='';break;
    case 'available': title='发现新版本 '+v;detail=version+' · '+bytes(candidate.Size);control=button('downloadUpdate','下载更新','btn primary');break;
    case 'download': title='正在下载 '+v;detail=esc(u.Percent)+'% · '+bytes(candidate.Size);control=button('cancelUpdate','取消下载');break;
    case 'ready': title='版本 '+v+' 已通过校验';detail='文件传输或等待粘贴期间不会重启。';control=button('installUpdate','重启并更新','btn primary');break;
    case 'error': title='未能更新，当前版本 '+esc(state.Version);break;
  }
  const pending=['available','download','ready'].includes(u.Stage);
  const notes=pending&&candidate.Notes?`<p class="release">${esc(candidate.Notes)}</p>`:'';
  const after=u.Stage==='ready'?setting('推迟安装','本次保持当前版本',button('deferUpdate','下次启动时安装')):'';
  const imp=['checking','download','verify','ready'].includes(u.Stage)?'':setting('导入更新包','支持通用或 Mac 版签名包（.scup）',button('importUpdate','选择更新包'));
  return section('软件更新','<small>仅局域网</small>')+`<div class="panel">
    ${setting(title,detail,control)}${notes}${after}
    ${setting('自动检查更新','启动、设备上线时及每 6 小时检查',toggle('switch','Check','自动检查更新',p.Check))}
    ${setting('发现新版本后','',select('autoMode',p.AutoMode,[[0,'仅提醒'],[1,'下载，下次启动安装'],[2,'下载，后台空闲时安装']],'更新策略'))}
    ${imp}
    ${setting('分享已验证的更新','允许已配对的 Mac 获取安装成功的版本',toggle('switch','Share','分享已验证的更新',p.Share))}
  </div><p class="hint">新版来自已配对设备。在 Windows 端导入通用包后，这台 Mac 只下载适用版本。</p>`;
}
function settings() {
  const p=state.Settings;
  return heading('应用设置',tag)+
    `<div class="panel">${setting('本机名称',esc(state.Name)+' · '+esc(state.IP),button('me','编辑'))}
    ${setting('外观','',select('theme',p.Theme,[[0,'跟随系统'],[1,'浅色'],[2,'深色']],'外观'))}
    ${setting('自动重连','自动连接重新上线的已配对设备',toggle('switch','Reconnect','自动重连',p.Reconnect))}</div>
    ${section('同步与缓存')}<div class="panel">
    ${setting('截图同时提供 PNG 文件','可粘贴到访达或桌面。部分聊天应用会优先粘贴附件。',toggle('switch','PNG','同时提供 PNG 文件',p.PNG))}
    ${setting('缓存目标容量','当前剪贴板可暂时超出，下载时预留 1 GB。',select('quota',p.CacheMB,[[256,'256 MB'],[1024,'1 GB'],[2048,'2 GB'],[4096,'4 GB']],'缓存容量'))}
    ${setting('保留时间','',select('days',p.Days,[[1,'1 天'],[3,'3 天'],[7,'7 天']],'保留时间'))}
    ${setting('已用 '+bytes(state.CacheUsed||0),'仅清理闲置的图片和临时文件',button('purge','立即清理'))}</div>
    ${updatePanel()}<p class="hint">关闭窗口后，速传会在菜单栏中继续运行。复制密码等敏感内容前，请先暂停同步。</p>`;
}
function content(){
  switch(page) {
    case 'home':return overview();
    case 'settings':return settings();
    case 'devices':return devicesPage();
    case 'history':return heading('传输记录','<div class="row">'+button('clear','清空记录','btn','','history')+button('chooseFiles','选择文件发送','btn primary','file')+'</div>')+prepare()+records(state.Rows)+
      '<p class="hint">仅显示本次运行的最近 120 条记录。不会记录剪贴板正文或文件路径。</p>';
    case 'logs':return heading('诊断日志',`<div class="row">${button('clear','清空日志','btn','','logs')}${button('diagnose','检查连接','btn primary','refresh')}</div>`)+
      `<p class="hint">本机 IP　${esc(state.IP)}　 ·　 TCP 47861　 ·　 mDNS 5353</p><div class="panel">${state.Logs.map(l=>`<div class="log"><time>${clock(l.At)}</time>${esc(l.Message)}</div>`).join('')||empty('logs','暂无诊断日志')}</div>`;
  }
}
function dialogBody() {
  const q=state.Pair;
  const title=(s,close=true)=>`<div class="title"><h2 id="modal-title">${s}</h2>${close?'<button aria-label="关闭" class="icon" data-op="close">'+icon('close')+'</button>':''}</div>`;
  const actions=(...buttons)=>'<div class="actions">'+buttons.join('')+'</div>';
  const input=(label,value,place='',len=24)=>`<label for="input">${label}</label><input id="input" maxlength="${len}" spellcheck="false" autocomplete="off" value="${esc(value)}" placeholder="${place}">`;
  const cancel=button('close','取消');
  if(q){
    return title(q.Incoming?'收到配对请求':'核对配对码',false)+
      `<p>对方设备　<b>${esc(q.Peer.Name)}</b></p><p>${esc(q.Peer.Addr)}</p>
      <div class="code">${esc(q.Code.slice(0,3))} ${esc(q.Code.slice(3))}</div>
      <p>${q.Waiting?'已确认，等待对方操作…':'请在两台电脑上核对六位数字。仅确认本人发起且两端数字一致的配对。'}</p>`+
      actions(button('reject',q.Waiting?'取消配对':'拒绝'),q.Waiting?'':button('agree','数字一致','btn primary'));
  }
  if (state.Connecting) return title('正在连接',false)+empty('link','正在联系对方设备，请稍候…');
  if(state.First) return title('欢迎使用速传',false)+
    `<div class="hero"><img src="${document.querySelector('header img').src}" draggable="false" alt=""></div>
     <p>给这台 Mac 取个容易辨认的名称。配对后，已允许的设备可以互相同步文字、图片和文件。</p>`+
     input('本机名称',state.Name)+actions(button('saveLater','稍后配对'),button('saveAdd','添加设备','btn primary'));
  const d=state.Peers.find(p=>p.ID===selected);
  switch(sheet){
    case 'add':return title('添加设备')+`<p>在同一局域网的另一台电脑上打开速传。<br>本机 IP　${esc(state.IP)}</p>
      ${section('附近未配对的设备',button('scan','刷新','link','refresh'))}
      <div class="devices-list">${deviceList(true)}</div>
      ${input('手动输入对方的 IP 地址','','例如 192.168.1.20',24)}
      ${actions(cancel,button('manual','连接','btn primary'))}`;
    case 'me':return title('本机设置')+`<p>macOS · ${esc(state.IP)}</p>`+input('本机名称',state.Name)+actions(cancel,button('saveName','保存','btn primary'));
    case 'peer':
      if (!d) return '';
      return title('设备设置')+`<div class="row">${online(d)}<p>${address(d)}</p></div>`+
        input('设备备注（仅本机可见）',d.Name)+
        `<div class="panel">${setting('向这台设备发送','',toggle('send',d.ID,'允许发送',d.Send))}
        ${setting('接收这台设备的内容','',toggle('receive',d.ID,'允许接收',d.Receive))}</div>`+
        actions(button('askRemove','解除配对','link danger'),'<div class="spacer"></div>',button('ping','检查连接','btn','',d.ID),button('rename','保存备注','btn primary'));
    case 'remove':
      if (!d) return '';
      return title('解除配对')+'<p>移除「'+esc(d.Name)+'」后，需重新确认配对才能互传。</p>'+
        actions(cancel,button('remove','确认移除','btn danger','',d.ID));
    default:return '';
  }
}
function showDialog() {
  const existing=modal.querySelector('#input');
  const keep=existing && existing===document.activeElement;
  const pos=keep?[existing.selectionStart,existing.selectionEnd]:null;
  const prev=modal.dataset.sheet;
  const active=state.Pair?'verify':state.Connecting?'connecting':state.First?'first':sheet;
  const html=dialogBody();
  if (!html) {if(modal.open)modal.close();modal.innerHTML='';modal.dataset.sheet='';return}
  modal.innerHTML=html+'<div class="toast"></div>';
  modal.dataset.sheet=active;
  if(!modal.open)modal.showModal();
  const field=$('input');
  if(field&&prev===active&&existing) {
    field.value=existing.value;
    if(keep){field.focus();field.setSelectionRange(...pos)}
  } else if(field&&(active==='first'||active==='me')){field.focus();field.select()}
}
function toast(message) {
  clearTimeout(toastTimer);
  const el=modal.open?modal.querySelector('.toast'):$('notice');
  el.textContent=message;
  toastTimer=setTimeout(()=>el.textContent='',3200);
}
function theme(){
  document.documentElement.classList.toggle('dark',state.Settings.Theme===2||(!state.Settings.Theme&&system.matches));
}
function paint() {
  if(!state)return;
  theme();
  const nav=keys=>keys.map(k=>button(k,pages[k],k===page?'current':'',k)).join('');
  $('nav').innerHTML=nav(['home','devices','history']);
  $('tools').innerHTML=nav(['logs','settings']);
  if(['ready','available'].includes(state.Update?.Stage)) {
    $('tools').querySelector('[data-op=settings]').insertAdjacentHTML('beforeend','<small class="update-dot">有更新</small>');
  }
  $('local').innerHTML=`${icon('laptop')}<span><b class="cut">${esc(state.Name)}</b><small>${esc(state.IP)}</small></span>${icon('next')}`;
  $('body').innerHTML=content();
  showDialog();
}
window.openPage=name=>{
  if(!Object.hasOwn(pages,name))return;
  page=name;sheet='';paint();
  document.querySelector('main').scrollTop=0;
};
window.render=next=>{
  const previous=state;
  state=next;
  if(!state.First && sendingName) {
    sheet=sendingName==='saveAdd'?'add':'';
    sendingName=false;
    if(sheet)post('scan');
  }
  if(previous?.Pair&&!state.Pair) {
    sheet='';
    if(state.Peers.some(d=>d.ID===previous.Pair.Peer.ID))page='devices';
  }
  paint();
  if(state.Serial!==lastNotice){lastNotice=state.Serial;toast(state.Message)}
};
function act(op,id='') {
  const text=$('input')?.value.trim()||'';
  if(state.Pair) {
    if(op==='reject'||op==='agree')post(op,state.Pair.Peer.ID,state.Pair.Code);
    return;
  }
  if(state.Connecting)return;
  if(Object.hasOwn(pages,op)){window.openPage(op);return}
  switch(op) {
    case 'close':if(!state.First){sheet='';showDialog()}return;
    case 'add':sheet='add';showDialog();post('scan');return;
    case 'me':case 'peer':sheet=op;selected=id;showDialog();return;
    case 'askRemove':sheet='remove';showDialog();return;
    case 'saveAdd':case 'saveLater':case 'saveName':
      if(!text){toast('请输入本机名称');return}
      sendingName=op;post('name','',text);return;
    case 'manual':if(!text){$('input').focus();toast('请输入对方的局域网 IP 地址');return}
      post('manual','',text);return;
    case 'rename':if(!text){toast('请输入设备备注');return}
      post(op,selected,text);sheet='';showDialog();return;
    case 'remove':sheet='';showDialog();post(op,id);return;
    default:post(op,id);
  }
}
document.addEventListener('click',event=>{
  const b=event.target.closest('button[data-op]');
  if(b)act(b.dataset.op,b.dataset.id);
});
document.addEventListener('change',event=>{
  if(event.target.dataset.select)post(event.target.dataset.select,'',event.target.value);
});
document.addEventListener('keydown',event=>{
  if(!event.isComposing&&event.key==='Enter'&&event.target.id==='input') {
    event.preventDefault();
    act(state.First?'saveAdd':sheet==='me'?'saveName':sheet==='add'?'manual':'rename');
  }
});
modal.addEventListener('cancel',event=>{event.preventDefault();act(state.Pair?'reject':'close')});
system.addEventListener('change',()=>{if(state)theme()});
for(const event of ['drop','dragover','contextmenu'])document.addEventListener(event,e=>e.preventDefault());
window.webkit.messageHandlers.suchuan.postMessage('ready');
