import { createRoot } from 'react-dom/client'
import Civil from './Civil'
import './index.css'
const theme = localStorage.getItem('bd-theme')
if (theme) document.documentElement.dataset.theme = theme
createRoot(document.getElementById('root')!).render(<Civil />)
