# SPDX-License-Identifier: GPL-2.0
import mmap,struct,os
from pathlib import Path
import sys
d=Path(sys.argv[1] if len(sys.argv)>1 else '.')  # directory containing memory.elf
f=open(d/'memory.elf','rb')
m=mmap.mmap(f.fileno(),0,access=mmap.ACCESS_READ)
def un(fmt,off):
    return struct.unpack_from('<'+fmt,m,off)
segs=[]
cpus=[]
for i in range(un('H',56)[0]):
    t,fl,off,va,pa,sz,ms,align=un('II6Q',un('Q',32)[0]+56*i)
    if t==1: segs.append((pa,pa+sz,off))
    if t!=4: continue
    end=off+sz
    while off<end:
        ns,ds,nt=un('III',off)
        name=m[off+12:off+12+ns]
        desc=off+12+(ns+3)//4*4
        if name==b'QEMU\0': cpus.append((un('Q',desc+136)[0],*un('QQ',desc+416)))
        off=desc+(ds+3)//4*4
def fo(pa,n=1):
    for a,b,o in segs:
        if a<=pa and pa+n<=b: return o+pa-a
    raise ValueError(f'uncaptured PA {pa:#x}')
def phys(pa,n):
    o=fo(pa,n)
    return m[o:o+n]
def readp(pa,n=8):
    return int.from_bytes(phys(pa,n),'little')
root=cpus[0][1]&~4095
def walk(va):
    table=root
    levels=([48] if cpus[0][2]&4096 else [])+[39,30,21,12]
    for sh in levels:
        val=readp(table+((va>>sh)&511)*8)
        if not val&1: raise ValueError(f'unmapped {va:#x} at {sh}')
        table=val&0xffffffffff000
        if sh==12 or (sh in (21,30) and val&128):
            mask=(1<<sh)-1
            return table&~mask | va&mask
def readv(va,n=8):
    assert va//4096==(va+n-1)//4096
    return readp(walk(va),n)
def scan(needle):
    for a,b,o in segs:
        pos=o
        while (pos:=m.find(needle,pos,o+b-a))!=-1:
            yield a+pos-o
            pos+=1
print('cpu rip cr3 cr4',[[hex(i) for i in c] for c in cpus])
devices=[a-288 for a in scan(b'enp1s0'+b'\0'*10) if a>=288 and readp(a-288+224,4)==2 and readp(a-288+56,4)==1500]
print('devices',list(map(hex,devices)))
dev,=devices
for k,o,n in [('state',168,8),('flags',176,4),('up',744,4),('down',748,4),('oper',792,4),('mode',796,1),('priv_len',848,4),('addr',1168,8),('next',1496,8),('prev',1504,8),('reg_state',1512,1)]:
    print(k,hex(readp(dev+o,n)))
print('mac',phys(walk(readp(dev+1168)),6).hex(':'))
for slide in range(0,0x80000000,0x200000):
    try: banner=phys(walk(0xffffffff82d207c0+slide),100)
    except ValueError: continue
    if banner.startswith(b'Linux version 7.3.4-300.fc45.x86_64'): break
else: raise ValueError('missing kernel banner')
print('slide',hex(slide),banner[:54])
def sym(addr): return addr+slide
direct=readv(sym(0xffffffff8348a6a8))
dv=direct+dev
print('direct map',hex(direct),'netdev VA',hex(dv),'crosscheck PA',hex(walk(dv)),'link_watch VA',hex(dv+1496))
assert walk(dv)==dev
for k,a in [('lweventlist',0xffffffff841fbb80),('lweventlist.prev',0xffffffff841fbb88),('flags',0xffffffff85002948),('nextevent',0xffffffff85002940),('jiffies_64',0xffffffff83e07a00),('linkwatch_work',0xffffffff841fbba0)]:
    print(k,'VA',hex(sym(a)),'PA',hex(walk(sym(a))),'val',hex(readv(sym(a))))
vi=dv+2816


def fields(label,obj,items):
    print(label,'VA',hex(obj),'PA',hex(walk(obj)))
    for k,o,n in items:
        print(' ',k,o,n,hex(readv(obj+o,n)))
vd=readv(vi)
assert readv(vi+16)==dv and readv(vd+872)==vi
fields('vi',vi,[('vdev',0,8),('cvq',8,8),('dev',16,8),('sq',24,8),('rq',32,8),('status',40,4),('max_queue_pairs',44,2),('curr_queue_pairs',46,2),('xdp_queue_pairs',48,2),('xdp_enabled',50,1),('config_work.data',112,8),('entry.next',120,8),('entry.prev',128,8),('work.func',136,8),('rx_mode_work.data',144,8)])
fields('vdev',vd,[('index',0,4),('failed',4,1),('core_enabled',5,1),('driver_disabled',6,1),('pending',7,1),('lock',8,4),('id',808,4),('vendor',812,4),('config',816,8),('vqs.next',840,8),('vqs.prev',848,8),('features',856,8),('features[1]',864,8),('priv',872,8),('modern.common',904,8),('modern.device',912,8),('is_legacy',1008,1)])
for k,addr in [('device_status',readv(vd+904)+20),('net.status',readv(vd+912)+6)]:
    print(k,'VA',hex(addr),'MMIO PA',hex(walk(addr)))
print('rx/tx queues from driver',hex(readv(readv(vi+32))),hex(readv(readv(vi+24))))
print('rq0 xdp_prog',hex(readv(readv(vi+32)+520)))
pos=readv(vd+840)
seen=set()
while pos!=vd+840:
    assert pos not in seen and readv(pos+32)==vd
    seen.add(pos)
    name=phys(walk(readv(pos+24)),20).split(b'\0')[0]
    fields(str(name),pos,[('index',40,4),('num_free',44,4),('num_max',48,4),('reset',52,1),('broken',66,1),('layout',72,4),('last_used_idx',92,2),('num',104,4),('avail ptr',120,8),('used ptr',128,8),('avail_shadow',138,2)])
    assert readv(pos+72,4) in (0,2)
    print('  avail.idx used.idx',readv(readv(pos+120)+2,2),readv(readv(pos+128)+2,2))
    pos=readv(pos)


fields('additional net_device flags',dv,[('gflags',480,2),('proto_down',2512,1),('proto_down_word',2512,8)])
def vb(va,n):
    buf=b''
    while n:
        size=min(n,4096-va%4096)
        buf+=phys(walk(va),size)
        va+=size
        n-=size
    return buf
head=sym(0xffffffff83e11280)+2728
tl=readv(head)
visited=set()
while tl!=head:
    assert tl not in visited
    visited.add(tl)
    task=tl-2728
    if readv(task+2936,4)==513: break
    tl=readv(tl)
else: raise ValueError('networkd PID missing')
print('process',vb(task+3472,16).split(b'\0')[0])
fdt=readv(readv(task+3536)+32)
for fd in range(readv(fdt,4)):
    fp=readv(readv(fdt+8)+8*fd)
    if not fp or readv(fp+8)!=sym(0xffffffff82ca50e0): continue
    so=readv(fp+24)
    if readv(so+32)!=sym(0xffffffff82cb8480): continue
    sk=readv(so+24)
    if readv(sk+548,2)!=0: continue
    print('NETLINK_ROUTE fd,portid,drops,qlen',fd,readv(sk+816,4),readv(sk+136,4),readv(sk+184,4))
    q=sk+168
    skb=readv(q)
    for idx in range(readv(sk+184,4)):
        assert skb!=q
        data=vb(readv(skb+208),readv(skb+112,4))
        off=0
        while off+16<=len(data):
            size,kind,flags,seq,pid=struct.unpack_from('<IHHII',data,off)
            if size<16 or off+size>len(data): break
            print(' queued msg type,seq,pid',kind,seq,pid)
            if kind in (16,17) and size>=32:
                fam,_,typ,ifi,ifi_flags,change=struct.unpack_from('<BBHiII',data,off+16)
                vals={}
                at=off+32
                while at+4<=off+size:
                    n,t=struct.unpack_from('<HH',data,at)
                    if n<4 or at+n>off+size: break
                    if t in (3,16,33,47,48): vals[t]=data[at+4:at+n].hex()
                    at+=(n+3)&~3
                print('  family ifindex flags change attrs',fam,ifi,hex(ifi_flags),hex(change),vals)
            off+=(size+3)&~3
        skb=readv(skb)
    assert skb==q

