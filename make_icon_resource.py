"""Generate Windows COFF resource assembly from the bundled ICO. Run with Python and clang."""
import struct, pathlib, subprocess, tempfile
p=pathlib.Path(__file__).resolve().parent
b=(p/'icon.ico').read_bytes(); count=struct.unpack_from('<H',b,4)[0]
entries=[struct.unpack_from('<BBBBHHII',b,6+16*i) for i in range(count)]
group=struct.pack('<HHH',0,1,count)+b''.join(struct.pack('<BBBBHHIH',*e[:-1],i+1) for i,e in enumerate(entries))
a=['.section .rsrc,"dr"','.p2align 2','base:']
def directory(label,n): a.extend([label+':','.long 0,0','.short 0,0,0,'+str(n)])
def child(n,label,isdir=True): a.extend([f'.long {n}',f'.long {"0x80000000 + " if isdir else ""}({label}-base)'])
directory('root',2);child(3,'icons');child(14,'groups');directory('icons',count)
for i in range(count):child(i+1,f'lang{i}')
directory('groups',1);child(101,'grouplang')
for i in range(count):directory(f'lang{i}',1);child(1033,f'entry{i}',False)
directory('grouplang',1);child(1033,'groupentry',False)
for i,e in enumerate(entries):a.extend([f'entry{i}:',f'.rva data{i}',f'.long {e[-2]},0,0'])
a.extend(['groupentry:','.rva groupdata',f'.long {len(group)},0,0'])
def emit(label,data):
 a.extend(['.p2align 2',label+':']);a.extend('.byte '+','.join(map(str,data[i:i+32])) for i in range(0,len(data),32))
for i,e in enumerate(entries):emit(f'data{i}',b[e[-1]:e[-1]+e[-2]])
emit('groupdata',group)
with tempfile.TemporaryDirectory() as tmp:
 s=pathlib.Path(tmp)/'icon.s';s.write_text('\n'.join(a)+'\n');subprocess.run(['clang','--target=x86_64-w64-windows-gnu','-c',str(s),'-o',str(p/'icon_windows_amd64.syso')],check=True)
# The Go internal PE linker expects resource relocations to carry section-relative addends.
f=p/'icon_windows_amd64.syso'; raw=bytearray(f.read_bytes()); nsec=struct.unpack_from('<H',raw,2)[0]; symtab,nsyms=struct.unpack_from('<II',raw,8)
for i in range(nsec):
 h=20+i*40
 if raw[h:h+8].rstrip(b'\0')!=b'.rsrc':continue
 _,dataoff,reloff=struct.unpack_from('<III',raw,h+16); nr=struct.unpack_from('<H',raw,h+32)[0]
 section_sym=next(j for j in range(nsyms) if raw[symtab+j*18:symtab+j*18+8].rstrip(b'\0')==b'.rsrc')
 for j in range(nr):
  off,idx,typ=struct.unpack_from('<IIH',raw,reloff+j*10)
  val=struct.unpack_from('<I',raw,symtab+idx*18+8)[0]
  struct.pack_into('<I',raw,dataoff+off,val)
  struct.pack_into('<I',raw,reloff+j*10+4,section_sym)
f.write_bytes(raw)
